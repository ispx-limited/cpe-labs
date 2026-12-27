package chipset

import (
	"fmt"
	"sort"
	"strings"
)

// What iw prints for a Qualcomm radio on the mainline ath11k driver, as
// OpenWrt 24.10 runs it (iw 6.9, interfaces named phy0-ap0), and what
// hostapd_cli prints for a network there.
//
// Nothing here is captured from a gateway. The text of each line is the
// format string in iw's source (survey.c, station.c, interface.c, scan.c,
// phy.c), and which lines appear follows the fields ath11k fills in the
// Linux source (drivers/net/wireless/ath/ath11k/mac.c and wmi.c) and the
// ones mac80211 adds for every driver. What only a gateway can show, the
// firmware leaving a field at zero or updating it rarely, is not modelled.

func (e *Engine) iw(h *Home, args []string) Result {
	if len(args) == 0 {
		return fail(1, "Usage:\tiw [options] command")
	}
	switch args[0] {
	case "dev":
		if len(args) == 1 {
			return ok(e.iwDevices(h))
		}
		b := e.bss(h, args[1])
		if b == nil {
			return fail(237, "command failed: No such device (-19)")
		}
		switch strings.Join(args[2:], " ") {
		case "info":
			return ok(e.iwInterface(h, b, ""))
		case "survey dump":
			return ok(e.iwSurvey(b))
		case "station dump":
			return ok(e.iwStations(h, b))
		case "scan dump":
			return ok(e.iwScan(h, b))
		}
	case "phy":
		if len(args) < 3 {
			break
		}
		r := e.radio(h, args[1])
		if r == nil {
			return fail(237, "command failed: No such file or directory (-2)")
		}
		switch strings.Join(args[2:], " ") {
		case "channels":
			return ok(iwChannels(h, r))
		case "info":
			mask := 1<<r.TxChains - 1
			rx := 1<<r.RxChains - 1
			return ok(fmt.Sprintf("Wiphy %s\n\twiphy index: %d\n\tAvailable Antennas: TX %#x RX %#x\n\tConfigured Antennas: TX %#x RX %#x\n",
				e.Family.radioName(r), r.Index, mask, rx, mask, rx))
		}
	}
	return fail(1, "Usage:\tiw [options] command\nDo NOT screenscrape this tool, we don't consider its output stable.")
}

// hostapd answers hostapd_cli get_config: what iw does not know of a
// network, its security and its EasyMesh role. The lines are the ones
// hostapd's control interface writes (hostapd/ctrl_iface.c). A network
// with WPS configured would print its passphrase here as well; these
// have none.
func (e *Engine) hostapd(h *Home, args []string) Result {
	ifname := ""
	for len(args) >= 2 && (args[0] == "-i" || args[0] == "-p") {
		if args[0] == "-i" {
			ifname = args[1]
		}
		args = args[2:]
	}
	b := e.bss(h, ifname)
	if b == nil {
		return fail(255, "Failed to connect to hostapd - wpa_ctrl_open: No such file or directory")
	}
	if strings.Join(args, " ") != "get_config" {
		return fail(255, "Unknown command '%s'", strings.Join(args, " "))
	}
	var w strings.Builder
	fmt.Fprintf(&w, "bssid=%s\nssid=%s\nwps_state=disabled\n", b.BSSID, b.SSID)
	// hostapd numbers the roles the other way round from the bits of
	// the Multi-AP element: 1 is a backhaul network, 2 a fronthaul one.
	switch {
	case strings.HasPrefix(b.Role, "Backhaul"):
		w.WriteString("multi_ap=1\n")
	case strings.HasPrefix(b.Role, "Fronthaul"):
		w.WriteString("multi_ap=2\n")
	}
	keys := map[string]string{
		"WPA2-Personal":            "WPA-PSK ",
		"WPA3-Personal-Transition": "WPA-PSK SAE ",
		"WPA3-Personal":            "SAE ",
	}[b.Security]
	if keys != "" {
		fmt.Fprintf(&w, "wpa=2\nkey_mgmt=%s\ngroup_cipher=CCMP\nrsn_pairwise_cipher=CCMP\n", keys)
	}
	return ok(w.String())
}

func (e *Engine) ifindex(h *Home, b *BSS) int {
	for i, x := range h.BSSes {
		if x == b {
			return 10 + i
		}
	}
	return 0
}

func (e *Engine) iwDevices(h *Home) string {
	var w strings.Builder
	for i := len(h.Radios) - 1; i >= 0; i-- {
		r := h.Radios[i]
		fmt.Fprintf(&w, "phy#%d\n", r.Index)
		for _, b := range r.BSSes {
			w.WriteString(e.iwInterface(h, b, "\t"))
		}
	}
	return w.String()
}

func (e *Engine) iwInterface(h *Home, b *BSS, indent string) string {
	r := b.Radio
	var w strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&w, indent+format+"\n", args...) }
	p("Interface %s", e.Family.bssName(b))
	p("\tifindex %d", e.ifindex(h, b))
	p("\twdev 0x%x", uint64(r.Index)<<32|uint64(b.Index+1))
	p("\taddr %s", b.BSSID)
	p("\tssid %s", b.SSID)
	p("\ttype AP")
	if indent == "" {
		p("\twiphy %d", r.Index)
	}
	if b.Up {
		p("\tchannel %d (%d MHz), width: %d MHz, center1: %d MHz", r.Channel, frequency(r.Channel), r.Width, frequency(centre(r.Channel, r.Width)))
		p("\ttxpower %d.00 dBm", txPower(r.Channel))
	}
	return w.String()
}

// txPower is the most a radio may send on a channel under the United
// Kingdom's rules, in dBm, as the regulatory database has it.
func txPower(channel int) int {
	switch {
	case channel <= 14:
		return 20
	case channel >= 100 && channel <= 140:
		return 30
	}
	return 23
}

// iwSurvey answers survey dump. On the channel in use ath11k reports the
// time since the radio started and how much of it the channel was busy,
// receiving and transmitting. On the others it reports what its last
// scan measured while it was there, and no receive or transmit time.
func (e *Engine) iwSurvey(b *BSS) string {
	r := b.Radio
	scanned := map[int]ScanChannel{}
	seen := map[int]bool{}
	var channels []int
	add := func(c int) {
		if !seen[c] {
			seen[c] = true
			channels = append(channels, c)
		}
	}
	for _, c := range r.Channels {
		add(c)
	}
	for _, sc := range r.Scan {
		scanned[sc.Channel] = sc
		add(sc.Channel)
	}
	add(r.Channel)
	sort.Ints(channels)

	name := e.Family.bssName(b)
	a := e.air[r.Index]
	var w strings.Builder
	for _, c := range channels {
		fmt.Fprintf(&w, "Survey data from %s\n", name)
		if c == r.Channel {
			fmt.Fprintf(&w, "\tfrequency:\t\t\t%d MHz [in use]\n", frequency(c))
			fmt.Fprintf(&w, "\tnoise:\t\t\t\t%d dBm\n", r.Noise)
			fmt.Fprintf(&w, "\tchannel active time:\t\t%d ms\n", uint64(a.Active))
			fmt.Fprintf(&w, "\tchannel busy time:\t\t%d ms\n", uint64(a.Busy))
			fmt.Fprintf(&w, "\tchannel receive time:\t\t%d ms\n", uint64(a.Rx))
			fmt.Fprintf(&w, "\tchannel transmit time:\t\t%d ms\n", uint64(a.Tx))
			continue
		}
		fmt.Fprintf(&w, "\tfrequency:\t\t\t%d MHz\n", frequency(c))
		sc, was := scanned[c]
		if !was {
			continue
		}
		// How long the scan stayed on the channel: a little over a
		// hundred milliseconds, the same for a channel every time.
		dwell := 105 + int(hash(fmt.Sprintf("%d/%d", r.Index, c))%20)
		fmt.Fprintf(&w, "\tnoise:\t\t\t\t%d dBm\n", sc.Noise)
		fmt.Fprintf(&w, "\tchannel active time:\t\t%d ms\n", dwell)
		fmt.Fprintf(&w, "\tchannel busy time:\t\t%d ms\n", dwell*sc.Busy/100)
	}
	return w.String()
}

// iwRate is a rate as iw writes it: the rate in units of 100 kbps with
// one decimal, then what it was sent with.
func (s *Station) iwRate(mcs int) string {
	m := s.mode()
	kbps := rate(m, mcs, s.NSS, s.Width, true)
	out := fmt.Sprintf("%d.%d MBit/s", kbps/1000, kbps%1000/100)
	width := ""
	if s.Width > 20 {
		width = fmt.Sprintf(" %dMHz", s.Width)
	}
	switch m {
	case phyHE:
		return out + width + fmt.Sprintf(" HE-MCS %d HE-NSS %d HE-GI 0 HE-DCM 0", mcs, s.NSS)
	case phyVHT:
		return out + fmt.Sprintf(" VHT-MCS %d", mcs) + width + fmt.Sprintf(" short GI VHT-NSS %d", s.NSS)
	}
	return out + fmt.Sprintf(" MCS %d", mcs+8*(s.NSS-1)) + width + " short GI"
}

func (e *Engine) iwStations(h *Home, b *BSS) string {
	r := b.Radio
	name := e.Family.bssName(b)
	now := e.now()
	var w strings.Builder
	for _, s := range b.Stations {
		sp := e.spent[s.MAC]
		if sp == nil {
			sp = &spent{}
		}
		rssi := chains(s.MAC, s.Signal, min(r.RxChains, 4))
		parts := make([]string, len(rssi))
		for i, v := range rssi {
			parts[i] = fmt.Sprint(v)
		}
		mfp := "no"
		if b.Security == "WPA3-Personal" || (b.Security == "WPA3-Personal-Transition" && s.mode() == phyHE) {
			mfp = "yes"
		}
		connected := min(s.Connected, int(h.Uptime.Seconds()))
		assoc := h.Uptime.Milliseconds() - int64(connected)*1000
		p := func(format string, args ...any) { fmt.Fprintf(&w, "\t"+format+"\n", args...) }

		fmt.Fprintf(&w, "Station %s (on %s)\n", s.MAC, name)
		p("inactive time:\t%d ms", s.Idle*1000+int(hash(s.MAC)%1000))
		p("rx bytes:\t%d", s.BytesReceived)
		p("rx packets:\t%d", s.PacketsReceived)
		p("tx bytes:\t%d", s.BytesSent)
		p("tx packets:\t%d", s.PacketsSent)
		p("tx retries:\t%d", s.Retries)
		p("tx failed:\t%d", s.RetriesExhausted)
		p("rx drop misc:\t%d", s.ErrorsReceived)
		p("signal:  \t%d [%s] dBm", s.Signal, strings.Join(parts, ", "))
		p("signal avg:\t%d dBm", s.Signal)
		p("tx bitrate:\t%s", s.iwRate(s.TxMCS))
		p("tx duration:\t%d us", uint64(sp.Tx))
		p("rx bitrate:\t%s", s.iwRate(s.rxMCS()))
		p("rx duration:\t%d us", uint64(sp.Rx))
		p("authorized:\tyes")
		p("authenticated:\tyes")
		p("associated:\tyes")
		p("preamble:\tlong")
		p("WMM/WME:\tyes")
		p("MFP:\t\t%s", mfp)
		p("TDLS peer:\tno")
		p("DTIM period:\t2")
		p("beacon interval:100")
		p("short slot time:yes")
		p("connected time:\t%d seconds", connected)
		p("associated at [boottime]:\t%d.%03ds", assoc/1000, assoc%1000)
		p("associated at:\t%d ms", now.UnixMilli()-int64(connected)*1000)
		p("current time:\t%d ms", now.UnixMilli())
	}
	return w.String()
}

// iwScan answers scan dump: the networks the radio's last scan heard.
// iw prints every element of a network's beacon. Here that is its name,
// its channel and its load, which is what a reader of neighbours needs.
func (e *Engine) iwScan(h *Home, b *BSS) string {
	r := b.Radio
	name := e.Family.bssName(b)
	load := map[int]ScanChannel{}
	for _, sc := range r.Scan {
		load[sc.Channel] = sc
	}
	var w strings.Builder
	for _, n := range neighbours(r) {
		ago := 800 + int64(hash(n.BSSID)%4000)
		seen := max(h.Uptime.Milliseconds()-ago, 0)
		tsf := uint64(hash(n.BSSID+"t")) * 1000
		sec := tsf / 1000 / 1000
		fmt.Fprintf(&w, "BSS %s(on %s)\n", n.BSSID, name)
		fmt.Fprintf(&w, "\tlast seen: %d.%03ds [boottime]\n", seen/1000, seen%1000)
		fmt.Fprintf(&w, "\tTSF: %d usec (%dd, %02d:%02d:%02d)\n", tsf, sec/60/60/24, sec/60/60%24, sec/60%60, sec%60)
		fmt.Fprintf(&w, "\tfreq: %d\n", frequency(n.Channel))
		w.WriteString("\tbeacon interval: 100 TUs\n")
		if r.Band == "2.4G" {
			w.WriteString("\tcapability: ESS Privacy ShortSlotTime (0x0411)\n")
		} else {
			w.WriteString("\tcapability: ESS Privacy SpectrumMgmt (0x0111)\n")
		}
		fmt.Fprintf(&w, "\tsignal: %d.00 dBm\n", n.Signal)
		fmt.Fprintf(&w, "\tlast seen: %d ms ago\n", ago)
		w.WriteString("\tInformation elements from Probe Response frame:\n")
		fmt.Fprintf(&w, "\tSSID: %s\n", n.SSID)
		// A 5 GHz beacon has no DS Parameter set: the channel is in its
		// HT operation element, which a 2.4 GHz one carries as well.
		if r.Band == "2.4G" {
			fmt.Fprintf(&w, "\tDS Parameter set: channel %d\n", n.Channel)
		}
		sc := load[n.Channel]
		fmt.Fprintf(&w, "\tBSS Load:\n\t\t * station count: %d\n\t\t * channel utilisation: %d/255\n\t\t * available admission capacity: 0 [*32us]\n",
			1+hash(n.BSSID+"s")%9, sc.Busy*255/100)
		offset := "no secondary"
		if r.Band != "2.4G" {
			offset = "above"
			if sideband(n.Channel, 40) == 1 {
				offset = "below"
			}
		}
		fmt.Fprintf(&w, "\tHT operation:\n\t\t * primary channel: %d\n\t\t * secondary channel offset: %s\n", n.Channel, offset)
	}
	return w.String()
}

// iwChannels answers phy channels: every channel of the radio's band,
// what may be sent on it, and for a radar channel whether the radio has
// watched it long enough to use it.
func iwChannels(h *Home, r *Radio) string {
	channels := append([]int(nil), r.Channels...)
	sort.Ints(channels)
	lo := centre(r.Channel, r.Width) - 2*(r.Width/20-1)
	hi := lo + 4*(r.Width/20-1)
	var w strings.Builder
	if r.Band == "2.4G" {
		w.WriteString("Band 1:\n")
	} else {
		w.WriteString("Band 2:\n")
	}
	for _, c := range channels {
		fmt.Fprintf(&w, "\t* %d MHz [%d] \n", frequency(c), c)
		fmt.Fprintf(&w, "\t  Maximum TX power: %d.0 dBm\n", txPower(c))
		if r.RadarChannels[c] {
			w.WriteString("\t  Radar detection\n")
		}
		w.WriteString("\t  Channel widths: 20MHz")
		if c <= 14 {
			if c-4 >= 1 {
				w.WriteString(" HT40-")
			}
			if c+4 <= 13 {
				w.WriteString(" HT40+")
			}
		} else {
			if sideband(c, 40) == 1 {
				w.WriteString(" HT40-")
			} else {
				w.WriteString(" HT40+")
			}
			w.WriteString(" VHT80")
		}
		w.WriteString("\n")
		if r.RadarChannels[c] {
			// A radar channel is usable until the radio has watched it
			// for a minute, and available once it has. Nothing has
			// changed either since the gateway started.
			state := "usable"
			if c >= lo && c <= hi && r.DFSState != "" {
				state = "available"
			}
			fmt.Fprintf(&w, "\t  DFS state: %s (for %d sec)\n\t  DFS CAC time: 60000 ms\n", state, int(h.Uptime.Seconds()))
		}
	}
	return w.String()
}
