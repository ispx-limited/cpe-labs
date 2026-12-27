package chipset

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"
)

// Family is a chipset's set of tools: which commands exist, how the
// gateway's interfaces are named, and how its log reads.
type Family string

const (
	// BroadcomWL is Broadcom's proprietary driver, read through wl and
	// the channel daemon's acs_cli2.
	BroadcomWL Family = "broadcom-wl"
	// QualcommIW is a Qualcomm radio on the mainline ath11k driver, as
	// OpenWrt runs it, read through iw.
	QualcommIW Family = "qualcomm-iw"
)

// Families are the families there are, in the order they are documented.
var Families = []Family{BroadcomWL, QualcommIW}

// Tools are the commands a family's gateway has.
func (f Family) Tools() []string {
	if f == BroadcomWL {
		return []string{"wl", "acs_cli2"}
	}
	return []string{"iw", "hostapd_cli"}
}

func (f Family) radioName(r *Radio) string {
	if f == BroadcomWL {
		return fmt.Sprintf("wl%d", r.Index)
	}
	return fmt.Sprintf("phy%d", r.Index)
}

func (f Family) bssName(b *BSS) string {
	if f == BroadcomWL {
		if b.Index == 0 {
			return fmt.Sprintf("wl%d", b.Radio.Index)
		}
		return fmt.Sprintf("wl%d.%d", b.Radio.Index, b.Index)
	}
	return fmt.Sprintf("phy%d-ap%d", b.Radio.Index, b.Index)
}

// Interfaces are the network interfaces a family's gateway has for a
// home's networks, the names an agent finds under /sys/class/net.
func (f Family) Interfaces(h *Home) []string {
	var out []string
	for _, b := range h.BSSes {
		out = append(out, f.bssName(b))
	}
	return out
}

// Result is what a command printed and how it ended.
type Result struct {
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr"`
	Code   int    `json:"code"`
}

func ok(out string) Result { return Result{Stdout: out} }

func fail(code int, format string, args ...any) Result {
	return Result{Stderr: fmt.Sprintf(format, args...) + "\n", Code: code}
}

// airtime is a radio's channel time since the gateway started, in
// milliseconds, as a driver counts it.
type airtime struct {
	Active, Busy, Rx, Tx float64
}

// spent is the time a radio has spent sending to and receiving from one
// client, in microseconds.
type spent struct {
	Tx, Rx float64
}

// bsData is what a radio's last bs_data read saw, which the next read is
// measured from.
type bsData struct {
	at    time.Time
	bytes map[string]uint64
}

// Engine answers a family's commands for one gateway. A tree holds what
// is true now; a driver's counters are sums over time, so the engine
// keeps those itself, adding to them from each reading of the tree.
type Engine struct {
	Family Family
	// Tree reads the gateway's parameters.
	Tree func() (map[string]string, error)
	// Log takes the lines the gateway's system log gains.
	Log io.Writer
	// Now is the clock, for tests.
	Now func() time.Time

	mu      sync.Mutex
	last    time.Time
	air     map[int]*airtime
	spent   map[string]*spent
	on      map[string]string // station MAC to the interface it was last on
	started bool
	bs      map[int]*bsData
}

// Run answers one command line.
func (e *Engine) Run(tool string, args []string) Result {
	e.mu.Lock()
	defer e.mu.Unlock()
	h, err := e.read()
	if err != nil {
		return fail(1, "%s: %v", tool, err)
	}
	switch {
	case e.Family == BroadcomWL && tool == "wl":
		return e.wl(h, args)
	case e.Family == BroadcomWL && tool == "acs_cli2":
		return e.acs(h, args)
	case e.Family == QualcommIW && tool == "iw":
		return e.iw(h, args)
	case e.Family == QualcommIW && tool == "hostapd_cli":
		return e.hostapd(h, args)
	}
	return fail(127, "%s: not found", tool)
}

// Tick reads the tree and brings the counters and the log up to date.
// A gateway's log gains a line when a client leaves whether or not
// anyone is running a command, so something has to call this between
// commands.
func (e *Engine) Tick() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, err := e.read()
	return err
}

// Home reads the gateway as it is now.
func (e *Engine) Home() (*Home, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.read()
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e *Engine) read() (*Home, error) {
	raw, err := e.Tree()
	if err != nil {
		return nil, err
	}
	h, err := Load(raw)
	if err != nil {
		return nil, err
	}
	e.advance(h)
	return h, nil
}

// advance adds the time since the last reading to every counter, at the
// shares the tree gives now.
func (e *Engine) advance(h *Home) {
	now := e.now()
	var dt float64 // milliseconds
	if !e.started {
		// A gateway that has been up a while has counted all that
		// time already.
		e.air, e.spent, e.on, e.bs = map[int]*airtime{}, map[string]*spent{}, map[string]string{}, map[int]*bsData{}
		dt = float64(h.Uptime.Milliseconds())
	} else {
		dt = float64(now.Sub(e.last).Milliseconds())
	}
	if dt < 0 {
		dt = 0
	}
	on := map[string]string{}
	for _, r := range h.Radios {
		a := e.air[r.Index]
		if a == nil {
			a = &airtime{}
			e.air[r.Index] = a
		}
		a.Active += dt
		a.Tx += dt * float64(r.Tx) / 100
		a.Rx += dt * float64(r.InBSS+r.OBSS) / 100
		a.Busy += dt * float64(r.Tx+r.Busy()) / 100

		// The radio's own airtime is its clients', each by the share
		// of the air the tree says it uses.
		stations := r.Stations()
		total := 0
		for _, s := range stations {
			total += max(s.AirtimeUse, 1)
		}
		for _, s := range stations {
			sp := e.spent[s.MAC]
			if sp == nil {
				sp = &spent{}
				e.spent[s.MAC] = sp
			}
			share := float64(max(s.AirtimeUse, 1)) / float64(total)
			// On the first reading a client has counted only since it
			// joined, not since the gateway started.
			d := dt
			if !e.started {
				d = min(dt, float64(s.Connected)*1000)
			}
			sp.Tx += d * 1000 * float64(r.Tx) / 100 * share
			sp.Rx += d * 1000 * float64(r.InBSS) / 100 * share
		}
		for _, b := range r.BSSes {
			for _, s := range b.Stations {
				on[s.MAC] = e.Family.bssName(b)
			}
		}
	}
	if e.started {
		e.logLeavers(on, now)
	}
	for mac := range e.spent {
		if _, here := on[mac]; !here {
			delete(e.spent, mac)
		}
	}
	e.on, e.last, e.started = on, now, true
}

// logLeavers writes the log line hostapd writes for each client that was
// connected at the last reading and is not now.
func (e *Engine) logLeavers(on map[string]string, now time.Time) {
	if e.Log == nil {
		return
	}
	var gone []string
	for mac := range e.on {
		if _, here := on[mac]; !here {
			gone = append(gone, mac)
		}
	}
	sort.Strings(gone)
	for _, mac := range gone {
		var line string
		if e.Family == BroadcomWL {
			line = fmt.Sprintf("%s gateway hostapd:  daemon:info %s: STA %s IEEE 802.11: disassociated\n",
				now.UTC().Format("2006-01-02T15:04:05.000+00:00"), e.on[mac], mac)
		} else {
			line = fmt.Sprintf("%s daemon.info hostapd: %s: STA %s IEEE 802.11: disassociated\n",
				now.UTC().Format("Mon Jan _2 15:04:05 2006"), e.on[mac], mac)
		}
		_, _ = io.WriteString(e.Log, line)
	}
}

func (e *Engine) radio(h *Home, name string) *Radio {
	for _, r := range h.Radios {
		if e.Family.radioName(r) == name {
			return r
		}
	}
	return nil
}

func (e *Engine) bss(h *Home, name string) *BSS {
	for _, b := range h.BSSes {
		if e.Family.bssName(b) == name {
			return b
		}
	}
	return nil
}

func upperMAC(mac string) string { return strings.ToUpper(mac) }
