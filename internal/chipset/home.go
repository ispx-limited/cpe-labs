// Package chipset prints a simulated gateway's Wi-Fi the way a chipset's
// own command line tools print it, so an agent that runs on a gateway and
// reads those tools can be run with no hardware.
//
// The Wi-Fi is the one cpe-sim already simulates: a profile's TR-181
// Device.WiFi. tree, read over the local control API. The same home is
// therefore seen through TR-069 or USP and through the chipset's tools,
// and the two agree. This file reads the tree into a Home. What a tool
// prints from a Home is in broadcom.go (wl and acs_cli2) and iw.go (iw on
// the mainline ath11k driver).
//
// A profile's vendor extensions are found by name whatever their prefix:
// X_00005E_Idle and X_ABCDEF_Idle are both Idle.
package chipset

import (
	"errors"
	"fmt"
	"hash/fnv"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Home is one gateway's Wi-Fi at the moment its tree was read.
type Home struct {
	Serial string
	Uptime time.Duration
	Radios []*Radio
	BSSes  []*BSS
}

// Radio is one radio and the airtime of the channel it is on. The shares
// are percentages of the channel's time.
type Radio struct {
	Index   int
	Band    string // 2.4G or 5G
	Channel int
	Width   int // MHz
	Noise   int // dBm

	Tx, InBSS, OBSS, NoCat int

	Glitch, BadPLCP, BadFCS            uint64
	BytesSent, BytesReceived           uint64
	PacketsSent, PacketsReceived       uint64
	Retransmissions, ErrorsSent, ErrRx uint64

	Temperature        int
	TxChains, RxChains int
	DFSState           string
	Channels           []int
	RadarChannels      map[int]bool
	Changes            []ChannelChange
	Scan               []ScanChannel
	Country            string
	BSSes              []*BSS
}

// Busy is the share of time the channel was taken by anything but this
// radio's own transmissions.
func (r *Radio) Busy() int { return r.InBSS + r.OBSS + r.NoCat }

// Idle is what is left of the channel's time.
func (r *Radio) Idle() int { return max(0, 100-r.Busy()-r.Tx) }

// Stations are the radio's connected clients, across its networks.
func (r *Radio) Stations() []*Station {
	var out []*Station
	for _, b := range r.BSSes {
		out = append(out, b.Stations...)
	}
	return out
}

// ChannelChange is one entry of a radio's channel history.
type ChannelChange struct {
	At      time.Time
	Channel int
	Reason  string
}

// ScanChannel is what the radio's last scan found on one channel.
type ScanChannel struct {
	Channel    int
	Neighbours int
	Busy       int // percent
	Noise      int // dBm
}

// BSS is one network of a radio.
type BSS struct {
	Index    int // its place among the radio's networks, from 0
	Radio    *Radio
	SSID     string
	BSSID    string
	Role     string
	MultiAP  string
	Security string // TR-181 ModeEnabled
	Up       bool
	Stations []*Station
}

// Station is one connected client.
type Station struct {
	MAC      string // lower case, colon separated
	Standard string // n, ac or ax
	Signal   int
	Noise    int

	TxMCS, NSS, Width int
	MaxMCS            []int
	MaxRate           int // Mbps

	BytesSent, BytesReceived     uint64
	PacketsSent, PacketsReceived uint64
	Retries, RetriesExhausted    uint64
	ErrorsSent, ErrorsReceived   uint64

	RetryPercent int
	AirtimeUse   int
	Idle         int
	Connected    int
	Capabilities []string
	Dropped      uint64
	Queued       int
	Backhaul     bool
}

var vendorPrefix = regexp.MustCompile(`X_[0-9A-Za-z-]+?_`)

// params is a tree as the control API gives it, with every vendor prefix
// removed from its names.
type params map[string]string

func newParams(raw map[string]string) params {
	p := make(params, len(raw))
	for k, v := range raw {
		p[vendorPrefix.ReplaceAllString(k, "")] = v
	}
	return p
}

func (p params) str(path string) string { return p[path] }

func (p params) num(path string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(p[path]))
	return n
}

func (p params) count(path string) uint64 {
	n, _ := strconv.ParseUint(strings.TrimSpace(p[path]), 10, 64)
	return n
}

// instances are the instance numbers of a table, in order.
func (p params) instances(table string) []int {
	seen := map[int]bool{}
	for k := range p {
		rest, ok := strings.CutPrefix(k, table)
		if !ok {
			continue
		}
		head, _, _ := strings.Cut(rest, ".")
		if n, err := strconv.Atoi(head); err == nil {
			seen[n] = true
		}
	}
	out := make([]int, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Ints(out)
	return out
}

// ref is the instance number a reference such as Device.WiFi.Radio.2
// ends in.
func ref(v string) int {
	v = strings.TrimSuffix(strings.TrimSpace(v), ".")
	n, _ := strconv.Atoi(v[strings.LastIndex(v, ".")+1:])
	return n
}

// Load reads a Home from a tree's Device.WiFi. and Device.DeviceInfo.
// parameters.
func Load(raw map[string]string) (*Home, error) {
	p := newParams(raw)
	h := &Home{
		Serial: p.str("Device.DeviceInfo.SerialNumber"),
		Uptime: time.Duration(p.num("Device.DeviceInfo.UpTime")) * time.Second,
	}
	radios := map[int]*Radio{}
	for n, i := range p.instances("Device.WiFi.Radio.") {
		r := loadRadio(p, i)
		r.Index = n
		radios[i] = r
		h.Radios = append(h.Radios, r)
	}
	if len(h.Radios) == 0 {
		return nil, errors.New("the tree has no Device.WiFi.Radio table")
	}
	ssids := map[int]*BSS{}
	for _, i := range p.instances("Device.WiFi.SSID.") {
		base := fmt.Sprintf("Device.WiFi.SSID.%d.", i)
		r := radios[ref(p.str(base+"LowerLayers"))]
		if r == nil {
			continue
		}
		b := &BSS{
			Index:   len(r.BSSes),
			Radio:   r,
			SSID:    p.str(base + "SSID"),
			Role:    p.str(base + "Role"),
			MultiAP: p.str(base + "MultiAP"),
			Up:      strings.EqualFold(p.str(base+"Status"), "Up"),
		}
		b.BSSID = bssid(h.Serial, r.Index, b.Index)
		r.BSSes = append(r.BSSes, b)
		h.BSSes = append(h.BSSes, b)
		ssids[i] = b
	}
	for _, i := range p.instances("Device.WiFi.AccessPoint.") {
		base := fmt.Sprintf("Device.WiFi.AccessPoint.%d.", i)
		b := ssids[ref(p.str(base+"SSIDReference"))]
		if b == nil {
			continue
		}
		b.Security = p.str(base + "Security.ModeEnabled")
		for _, j := range p.instances(base + "AssociatedDevice.") {
			sb := fmt.Sprintf("%sAssociatedDevice.%d.", base, j)
			if v, ok := p[sb+"Active"]; ok && v != "true" && v != "1" {
				continue
			}
			if s := loadStation(p, sb, b); s != nil {
				b.Stations = append(b.Stations, s)
			}
		}
	}
	return h, nil
}

func loadRadio(p params, i int) *Radio {
	base := fmt.Sprintf("Device.WiFi.Radio.%d.", i)
	r := &Radio{
		Band:            "5G",
		Channel:         p.num(base + "Channel"),
		Width:           mhz(p.str(base + "CurrentOperatingChannelBandwidth")),
		Noise:           p.num(base + "Stats.Noise"),
		NoCat:           p.num(base + "NoCategory"),
		Glitch:          p.count(base + "Glitch"),
		BadPLCP:         p.count(base + "Stats.PLCPErrorCount"),
		BadFCS:          p.count(base + "Stats.FCSErrorCount"),
		BytesSent:       p.count(base + "Stats.BytesSent"),
		BytesReceived:   p.count(base + "Stats.BytesReceived"),
		PacketsSent:     p.count(base + "Stats.PacketsSent"),
		PacketsReceived: p.count(base + "Stats.PacketsReceived"),
		Retransmissions: p.count(base + "Retransmissions"),
		ErrorsSent:      p.count(base + "Stats.ErrorsSent"),
		ErrRx:           p.count(base + "Stats.ErrorsReceived"),
		TxChains:        p.num(base + "TxChains"),
		RxChains:        p.num(base + "RxChains"),
		DFSState:        p.str(base + "DFSState"),
		Channels:        channelList(p.str(base + "PossibleChannels")),
		RadarChannels:   map[int]bool{},
		Country:         p.str(base + "RegulatoryDomain"),
	}
	if strings.HasPrefix(p.str(base+"OperatingFrequencyBand"), "2.4") {
		r.Band = "2.4G"
	}
	if r.Width == 0 {
		r.Width = 20
	}
	if r.Noise >= 0 {
		r.Noise = -92
	}
	if r.TxChains == 0 {
		r.TxChains = 2
	}
	if r.RxChains == 0 {
		r.RxChains = r.TxChains
	}
	if r.Country == "" {
		r.Country = "GB"
	}
	for _, c := range channelList(p.str(base + "RadarChannels")) {
		r.RadarChannels[c] = true
	}
	name := p.str(base + "Name")
	for _, t := range p.instances("Device.DeviceInfo.TemperatureStatus.TemperatureSensor.") {
		tb := fmt.Sprintf("Device.DeviceInfo.TemperatureStatus.TemperatureSensor.%d.", t)
		if p.str(tb+"Name") == name {
			r.Temperature = p.num(tb + "Value")
		}
	}
	for _, c := range p.instances(base + "ChannelChange.") {
		cb := fmt.Sprintf("%sChannelChange.%d.", base, c)
		at, err := time.Parse(time.RFC3339, p.str(cb+"Time"))
		if err != nil {
			continue
		}
		r.Changes = append(r.Changes, ChannelChange{At: at, Channel: p.num(cb + "Channel"), Reason: p.str(cb + "Reason")})
	}
	sort.Slice(r.Changes, func(a, b int) bool { return r.Changes[a].At.Before(r.Changes[b].At) })

	// Wi-Fi Data Elements scale airtime so that 255 is all of it.
	de := fmt.Sprintf("Device.WiFi.DataElements.Network.Device.1.Radio.%d.", i)
	r.Tx = of255(p.num(de + "Transmit"))
	r.InBSS = of255(p.num(de + "ReceiveSelf"))
	r.OBSS = of255(p.num(de + "ReceiveOther"))
	// The four are simulated one by one and may add up to more than all
	// of the time. A radio cannot report that, so the others give way to
	// what the radio itself sent.
	if over := r.Tx + r.InBSS + r.OBSS + r.NoCat - 100; over > 0 {
		for _, share := range []*int{&r.OBSS, &r.NoCat, &r.InBSS} {
			cut := min(over, *share)
			*share -= cut
			over -= cut
		}
	}
	scan := de + "ScanResult.1.OpClassScan.1.ChannelScan."
	for _, s := range p.instances(scan) {
		sb := fmt.Sprintf("%s%d.", scan, s)
		// Data Elements writes noise as 802.11 does an average noise
		// power indicator: twice its level above -110 dBm.
		noise := r.Noise
		if v := p.num(sb + "Noise"); v > 0 {
			noise = -110 + v/2
		}
		r.Scan = append(r.Scan, ScanChannel{
			Channel:    p.num(sb + "Channel"),
			Neighbours: p.num(sb + "NeighborBSSNumberOfEntries"),
			Busy:       of255(p.num(sb + "Utilization")),
			Noise:      noise,
		})
	}
	// A radio is on one of its own channels, and scans its own channels,
	// whatever the profile lists as possible.
	have := map[int]bool{}
	for _, c := range r.Channels {
		have[c] = true
	}
	for _, c := range append([]int{r.Channel}, scanned(r.Scan)...) {
		if c > 0 && !have[c] {
			have[c] = true
			r.Channels = append(r.Channels, c)
		}
	}
	sort.Ints(r.Channels)
	return r
}

func scanned(scan []ScanChannel) []int {
	out := make([]int, len(scan))
	for i, sc := range scan {
		out[i] = sc.Channel
	}
	return out
}

func loadStation(p params, base string, b *BSS) *Station {
	mac := normaliseMAC(p.str(base + "MACAddress"))
	if mac == "" {
		return nil
	}
	s := &Station{
		MAC:              mac,
		Standard:         p.str(base + "OperatingStandard"),
		Signal:           p.num(base + "SignalStrength"),
		Noise:            b.Radio.Noise,
		TxMCS:            p.num(base + "TxMCS"),
		NSS:              p.num(base + "TxNSS"),
		Width:            p.num(base + "Bandwidth"),
		MaxRate:          p.num(base+"MaxSupportedDataDownlinkRate") / 1000,
		BytesSent:        p.count(base + "Stats.BytesSent"),
		BytesReceived:    p.count(base + "Stats.BytesReceived"),
		PacketsSent:      p.count(base + "Stats.PacketsSent"),
		PacketsReceived:  p.count(base + "Stats.PacketsReceived"),
		Retries:          p.count(base + "Stats.RetransCount"),
		RetriesExhausted: p.count(base + "Stats.FailedRetransCount"),
		ErrorsSent:       p.count(base + "Stats.ErrorsSent"),
		ErrorsReceived:   p.count(base + "Stats.ErrorsReceived"),
		RetryPercent:     p.num(base + "Retransmissions"),
		AirtimeUse:       p.num(base + "AirtimeUse"),
		Idle:             p.num(base + "IdleSeconds"),
		Connected:        p.num(base + "ConnectedSeconds"),
		Capabilities:     strings.Fields(p.str(base + "Capabilities")),
		Dropped:          p.count(base + "PacketsDropped"),
		Queued:           p.num(base + "PacketsQueued"),
		Backhaul:         strings.HasPrefix(b.Role, "Backhaul"),
	}
	if s.Signal >= 0 {
		s.Signal = -60
	}
	if s.NSS < 1 {
		s.NSS = 1
	}
	s.NSS = min(s.NSS, b.Radio.TxChains)
	// A client is never wider than the radio it is on.
	if s.Width == 0 || s.Width > b.Radio.Width {
		s.Width = b.Radio.Width
	}
	if b.Radio.Band == "2.4G" && s.Standard == "ac" {
		s.Standard = "n"
	}
	for _, m := range strings.Split(p.str(base+"MaxMCS"), ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(m)); err == nil {
			s.MaxMCS = append(s.MaxMCS, n)
		}
	}
	s.TxMCS = min(max(s.TxMCS, 0), s.mode().maxMCS(s.Width))
	return s
}

func of255(v int) int { return min(100, (v*100+127)/255) }

func mhz(v string) int {
	n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(v), "MHz"))
	return n
}

// channelList reads a TR-181 channel list such as "1-13" or
// "36-64,100-140". A 5 GHz range steps by four.
func channelList(v string) []int {
	var out []int
	for _, part := range strings.Split(v, ",") {
		lo, hi, isRange := strings.Cut(strings.TrimSpace(part), "-")
		a, err := strconv.Atoi(lo)
		if err != nil {
			continue
		}
		b := a
		if isRange {
			if b, err = strconv.Atoi(hi); err != nil {
				continue
			}
		}
		step := 1
		if a >= 36 {
			step = 4
		}
		for c := a; c <= b; c += step {
			out = append(out, c)
		}
	}
	return out
}

// normaliseMAC writes each octet of a MAC address as two lower case hex
// digits, so 02:5E:1:0:0:7 becomes 02:5e:01:00:00:07. A value that is
// not six octets gives "".
func normaliseMAC(v string) string {
	parts := strings.Split(strings.TrimSpace(v), ":")
	if len(parts) != 6 {
		return ""
	}
	for i, part := range parts {
		n, err := strconv.ParseUint(part, 16, 8)
		if err != nil {
			return ""
		}
		parts[i] = fmt.Sprintf("%02x", n)
	}
	return strings.Join(parts, ":")
}

// bssid makes a network's address from the gateway's serial number: the
// same for a gateway on every read, locally administered, and different
// for each of its networks.
func bssid(serial string, radio, bss int) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(serial))
	v := h.Sum32()
	return fmt.Sprintf("02:5e:%02x:%02x:%02x:%02x", byte(v>>16), byte(v>>8), byte(v)&0xf0|byte(radio), bss)
}
