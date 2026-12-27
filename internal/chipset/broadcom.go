package chipset

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// What wl 17.10 and acs_cli2 print. The layout of every answer follows
// output captured from gateways on that driver, published with the
// broadcom-wl pack of github.com/ispx-limited/reflex (packs/broadcom-wl/
// samples). Commands outside that set are not answered.

// chanspec is a channel as wl writes it: 6, 36, 36l, 100/80.
func chanspec(channel, width int) string {
	switch width {
	case 20:
		return fmt.Sprint(channel)
	case 40:
		if sideband(channel, width) == 0 {
			return fmt.Sprintf("%dl", channel)
		}
		return fmt.Sprintf("%du", channel)
	}
	return fmt.Sprintf("%d/%d", channel, width)
}

// chanspecHex is the driver's 16 bit encoding of a channel: band, width,
// which 20 MHz of the wider channel is the primary one, centre channel.
func chanspecHex(channel, width int) int {
	v := map[int]int{20: 0x1000, 40: 0x1800, 80: 0x2000, 160: 0x2800}[width]
	if channel > 14 {
		v |= 0xc000
	}
	return v | sideband(channel, width)<<8 | centre(channel, width)
}

func (e *Engine) wl(h *Home, args []string) Result {
	ifname := "wl0"
	for len(args) >= 2 && (args[0] == "-i" || args[0] == "-a") {
		ifname, args = args[1], args[2:]
	}
	if len(args) == 0 {
		return fail(1, "wl: no command given")
	}
	b := e.bss(h, ifname)
	if b == nil {
		return fail(1, "wl: wl driver adapter not found")
	}
	r := b.Radio
	switch strings.Join(args, " ") {
	case "sta_info all":
		return ok(e.wlStations(b))
	case "map":
		return ok(fmt.Sprintf("%s:  %s\n", b.MultiAP, b.Role))
	case "ssid":
		return ok(fmt.Sprintf("Current SSID: \"%s\"\n", b.SSID))
	case "wpa_auth":
		return ok(wpaAuth(b.Security) + "\n")
	case "bss":
		if b.Up {
			return ok("up\n")
		}
		return ok("down\n")
	case "bs_data":
		return ok(e.wlAirtime(r))
	case "chanim_stats":
		return ok(wlChanim(h, r))
	case "dfs_status_all":
		return ok(wlDFS(r))
	case "counters":
		return ok(wlCounters(r))
	case "phy_tempsense":
		return ok(fmt.Sprintf("%d (0x%x)\n", r.Temperature, r.Temperature))
	case "txchain":
		return ok(chainMask(r.TxChains))
	case "rxchain":
		return ok(chainMask(r.RxChains))
	case "chan_info":
		return ok(wlChanInfo(r))
	}
	return fail(1, "wl: Unsupported")
}

func chainMask(n int) string {
	mask := 1<<n - 1
	return fmt.Sprintf("%d (0x%x)\n", mask, mask)
}

// wpaAuth is a network's security as the driver names it, after its
// bitmask.
func wpaAuth(mode string) string {
	switch mode {
	case "WPA3-Personal-Transition":
		return "0x40080 WPA2-PSK SAE"
	case "WPA3-Personal":
		return "0x40000 SAE"
	case "WPA2-Personal":
		return "0x80 WPA2-PSK"
	case "WPA-WPA2-Personal":
		return "0x84 WPA-PSK WPA2-PSK"
	}
	return "0x0 disabled"
}

func (s *Station) wlAuth(b *BSS) string {
	switch b.Security {
	case "WPA3-Personal":
		return "WPA3-SAE-PSK"
	case "WPA3-Personal-Transition":
		// Newer clients take WPA3 where both are offered.
		if s.mode() == phyHE {
			return "WPA3-SAE-PSK"
		}
		return "WPA2-PSK"
	case "None", "":
		return "OPEN"
	}
	return "WPA2-PSK"
}

var wlFlagBits = []struct {
	name string
	bit  uint32
}{
	{"BRCM", 0x1}, {"WME", 0x2}, {"PS", 0x100}, {"N_CAP", 0xc000}, {"VHT_CAP", 0x100000},
	{"HE_CAP", 0x400000}, {"AMPDU", 0x2000}, {"AMSDU", 0x10000}, {"GBL_RCLASS", 0x800000},
	{"DWDS_CAP", 0x1000000}, {"DWDS_ACTIVE", 0x2000000}, {"MAP", 0x4000000}, {"EHT_CAP", 0x40000000},
}

// wlFlags are a client's capability flags: what its 802.11 generation
// gives it, and whatever more the tree names (an extender's DWDS_ACTIVE
// and MAP).
func (s *Station) wlFlags() (uint32, string) {
	has := map[string]bool{"WME": true, "N_CAP": true, "AMPDU": true, "AMSDU": true}
	if s.mode() >= phyVHT {
		has["VHT_CAP"] = true
	}
	if s.mode() == phyHE {
		has["HE_CAP"] = true
	}
	for _, c := range s.Capabilities {
		switch c {
		case "N_CAP", "VHT_CAP", "HE_CAP":
		default:
			has[c] = true
		}
	}
	if has["DWDS_ACTIVE"] {
		has["DWDS_CAP"] = true
	}
	// Authenticated, associated and authorized are set and not named.
	mask := uint32(0x38)
	var names []string
	for _, f := range wlFlagBits {
		if has[f.name] {
			mask |= f.bit
			names = append(names, f.name)
		}
	}
	return mask, strings.Join(names, " ")
}

func (s *Station) wlRate(mcs int) string {
	switch s.mode() {
	case phyHE:
		return fmt.Sprintf("he mcs %d Nss %d Tx Exp %d bw%d txbf ldpc 2xLTF GI 0.8us auto", mcs, s.NSS, max(0, 2-s.NSS+1), s.Width)
	case phyVHT:
		return fmt.Sprintf("vht mcs %d Nss %d Tx Exp %d bw%d txbf ldpc sgi auto", mcs, s.NSS, max(0, 2-s.NSS+1), s.Width)
	}
	return fmt.Sprintf("mcs index %d stf mode %d auto", mcs+8*(s.NSS-1), min(3, s.NSS+1))
}

// roundTo10 is a rate as wl prints it, in kbps to the nearest ten.
func roundTo10(kbps int) int { return (kbps + 5) / 10 * 10 }

func (e *Engine) wlStations(b *BSS) string {
	var w strings.Builder
	r := b.Radio
	for n, s := range b.Stations {
		m := s.mode()
		flags, names := s.wlFlags()
		tx := rate(m, s.TxMCS, s.NSS, s.Width, true)
		rx := rate(m, s.rxMCS(), s.NSS, s.Width, true)
		rssi := chains(s.MAC, s.Signal, min(r.RxChains, 4))
		p := func(format string, args ...any) { fmt.Fprintf(&w, "\t "+format+"\n", args...) }

		fmt.Fprintf(&w, "[VER 8] STA %s:\n", upperMAC(s.MAC))
		p("chanspec %s (0x%x)", chanspec(r.Channel, s.Width), chanspecHex(r.Channel, s.Width))
		p("aid:%d ", n+1)
		if r.Band == "2.4G" {
			p("rateset [ 1 2 5.5 6 9 11 12 18 24 36 48 54 ]")
		} else {
			p("rateset [ 6 9 12 18 24 36 48 54 ]")
		}
		p("idle %d seconds", s.Idle)
		p("in network %d seconds", s.Connected)
		p("state: AUTHENTICATED ASSOCIATED AUTHORIZED")
		p("connection: SECURED")
		p("auth: %s", s.wlAuth(b))
		p("crypto: AES_CCM")
		p("flags 0x%x: %s", flags, names)
		p("flags2 0x0:")
		p("HT caps 0x6f: LDPC 40MHz SGI20 SGI40")
		if m >= phyVHT {
			p("VHT caps 0x63: LDPC SGI80 SU-BFR SU-BFE")
		}
		if m == phyHE {
			p("HE caps 0xf639: LDPC HE-HTC SU-BFR SU&MU-BFE")
			p("OMI 0x12a1: %dMhz rx=%dss tx=%dss ER_SU_DISABLE UL_MU_DISABLE ", s.Width, s.NSS, s.NSS)
		}
		mcast := s.PacketsSent / 20
		p("tx total pkts: %d", s.PacketsSent)
		p("tx total bytes: %d", s.BytesSent)
		p("tx ucast pkts: %d", s.PacketsSent-mcast)
		p("tx ucast bytes: %d", s.BytesSent-s.BytesSent/50)
		p("tx mcast/bcast pkts: %d", mcast)
		p("tx mcast/bcast bytes: %d", s.BytesSent/50)
		p("tx failures: %d", s.ErrorsSent)
		p("rx data pkts: %d", s.PacketsReceived)
		p("rx data bytes: %d", s.BytesReceived)
		p("rx data dur: 0")
		p("rx ucast pkts: %d", s.PacketsReceived)
		p("rx ucast bytes: %d", s.BytesReceived)
		p("rx mcast/bcast pkts: 0")
		p("rx mcast/bcast bytes: 0")
		p("rate of last tx pkt: %d kbps - %d kbps", roundTo10(tx), roundTo10(rate(m, s.TxMCS-3, s.NSS, s.Width, true)))
		p("rate of last rx pkt: %d kbps", roundTo10(rx))
		p("median tx rate: 0 kbps")
		p("median rx rate: 0 kbps")
		p("rx decrypt succeeds: %d", s.PacketsReceived)
		p("rx decrypt failures: 0")
		p("tx data pkts retried: 0")
		p("per antenna rssi of last rx data frame: %s", antennas(rssi, -1))
		p("per antenna average rssi of rx data frames: %s", antennas(rssi, 0))
		p("per antenna noise floor: %s", antennas(chains(s.MAC+"n", r.Noise, len(rssi)), 0))
		p("tx total pkts sent: %d", s.PacketsSent-mcast)
		p("tx pkts retries: %d", s.Retries)
		p("tx pkts retry exhausted: %d", s.RetriesExhausted)
		p("rx total pkts retried: %d", s.Retries/8)
		p("tx acked pkts: %d", s.PacketsSent-mcast-min(s.RetriesExhausted, s.PacketsSent-mcast))

		w.WriteString("MCS SET : [")
		for i := 0; i < 8*s.NSS; i++ {
			fmt.Fprintf(&w, " %d", i)
		}
		w.WriteString(" ]\n")
		if m >= phyVHT {
			for nss := 1; nss <= s.NSS; nss++ {
				if nss == 1 {
					w.WriteString("VHT SET :")
				} else {
					w.WriteString("        :")
				}
				for mcs := 0; mcs <= 9; mcs++ {
					fmt.Fprintf(&w, " %dx%d", mcs, nss)
				}
				w.WriteString(" \n")
			}
		}
		if m == phyHE {
			w.WriteString("HE SET  :\n            20/40/80 MHz:\n")
			for nss := 1; nss <= s.NSS; nss++ {
				top := 11
				if nss <= len(s.MaxMCS) {
					top = min(s.MaxMCS[nss-1], 11)
				}
				fmt.Fprintf(&w, "                NSS%d Tx: 0-%-2d        Rx: 0-%d\n", nss, top, top)
			}
		}
		fmt.Fprintf(&w, "smoothed rssi: %d\n", s.Signal)
		fmt.Fprintf(&w, "tx nrate\n%s\nrx nrate\n%s\n", s.wlRate(s.TxMCS), s.wlRate(s.rxMCS()))
		w.WriteString("wnm\n0x1:  BSS-Transition\n")
		for i, oui := range vendorOUIs(s) {
			fmt.Fprintf(&w, "VENDOR OUI VALUE[%d] %s \n", i, oui)
		}
		fmt.Fprintf(&w, "link bandwidth = %d MHZ \n", s.Width)
		fmt.Fprintf(&w, "Max Rate = %d Mbps\n", rate(m, m.maxMCS(s.Width), s.NSS, s.Width, true)/1000)
		w.WriteString("RRM capability = 0x0 \n")
		bands := r.Band
		if m == phyHE && r.Band == "5G" {
			bands = "2.4G 5G"
		}
		fmt.Fprintf(&w, "Frequency Bands Supported: %s \n", bands)
		w.WriteString("eml capabilities : 0x0\n")
	}
	return w.String()
}

// antennas writes per-antenna figures as wl does: always four, a chain
// the radio does not have as 0.
func antennas(v []int, shift int) string {
	out := make([]string, 4)
	for i := range out {
		out[i] = "0"
		if i < len(v) {
			out[i] = fmt.Sprint(v[i] + shift)
		}
	}
	return strings.Join(out, " ")
}

// vendorOUIs are the vendor elements a client sends: Microsoft's WMM in
// all of them, and one or two more that depend on who made it.
func vendorOUIs(s *Station) []string {
	out := []string{"00:50:F2"}
	extra := []string{"00:0C:E7", "00:17:F2", "00:90:4C", "00:10:18"}
	if s.Backhaul {
		return []string{"00:90:4C", "00:10:18", "00:50:F2", "50:6F:9A"}
	}
	return append(out, extra[hash(s.MAC)%uint32(len(extra))])
}

// wlAirtime answers bs_data: each client's share of the air and its
// throughput since the last time the radio was asked.
func (e *Engine) wlAirtime(r *Radio) string {
	now := e.now()
	prev := e.bs[r.Index]
	seen := &bsData{at: now, bytes: map[string]uint64{}}
	e.bs[r.Index] = seen

	type row struct {
		s    *Station
		mbps float64
	}
	var rows []row
	var total float64
	for _, s := range r.Stations() {
		seen.bytes[s.MAC] = s.BytesSent
		var mbps float64
		if prev != nil {
			if was, here := prev.bytes[s.MAC]; here && s.BytesSent >= was && now.After(prev.at) {
				mbps = float64(s.BytesSent-was) * 8 / 1e6 / now.Sub(prev.at).Seconds()
			}
		}
		rows = append(rows, row{s, mbps})
		total += mbps
	}
	var w strings.Builder
	w.WriteString("  Station Address   PHY Mbps  Data Mbps    Air Use   Data Use    Retries    bw   mcs   Nss   ofdma mu-mimo \n")
	var air float64
	for _, x := range rows {
		s := x.s
		// A client that sent nothing since the last read has no rate
		// to report.
		if x.mbps == 0 {
			fmt.Fprintf(&w, "%17s %10.1f %10.1f %9.1f%% %9.1f%% %9.1f%% %5s %5s %5s %6.1f%% %6.1f%% \n",
				upperMAC(s.MAC), 0.0, 0.0, 0.0, 0.0, 0.0, "-", "-", "-", 0.0, 0.0)
			continue
		}
		air += float64(s.AirtimeUse)
		fmt.Fprintf(&w, "%17s %10.1f %10.1f %9.1f%% %9.1f%% %9.1f%% %5d %5d %5d %6.1f%% %6.1f%% \n",
			upperMAC(s.MAC), float64(rate(s.mode(), s.TxMCS, s.NSS, s.Width, true))/1000, x.mbps,
			float64(s.AirtimeUse), 100*x.mbps/total, float64(s.RetryPercent), s.Width, s.TxMCS, s.NSS, 0.0, 0.0)
	}
	fmt.Fprintf(&w, "%17s %10s %10.1f %9.1f%%%10s%10s\n", "(overall)", "-", total, air, "-", "-")
	return w.String()
}

// glitches and bad PLCP headers follow what else is on the channel: the
// more of other networks and of interference, the more of both.
func glitch(obss, nocat int) int  { return 30 + 8*obss + 40*nocat }
func badPLCP(obss, nocat int) int { return 2 + obss/4 + 3*nocat }

func chanimRow(spec string, tx, inbss, obss, nocat, idle, noise int, stamp string, withBusy bool) string {
	cols := []any{spec, tx, inbss, obss, nocat, max(0, idle-45), 0, idle, tx * 3 / 4, b2i(nocat > 5),
		glitch(obss, nocat), badPLCP(obss, nocat), noise}
	if withBusy {
		cols = append(cols, idle, inbss+obss+nocat)
	}
	var w strings.Builder
	for _, c := range cols {
		fmt.Fprintf(&w, "%-8v", c)
	}
	return w.String() + stamp
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func wlChanim(h *Home, r *Radio) string {
	return "version: 4 \n" +
		"chspec  tx      inbss   obss    nocat   nopkt   doze    txop    goodtx  badtx   glitch  badplcp knoise  idle    busy    timestamps\n" +
		chanimRow(chanspec(r.Channel, r.Width), r.Tx, r.InBSS, r.OBSS, r.NoCat, r.Idle(), r.Noise,
			fmt.Sprintf("%d \n", h.Uptime.Milliseconds()%(1<<31)), true)
}

func wlDFS(r *Radio) string {
	spec := fmt.Sprintf("%s (0x%X)", chanspec(r.Channel, r.Width), chanspecHex(r.Channel, r.Width))
	if r.DFSState == "" || !r.RadarChannels[r.Channel] {
		// Not on a radar channel: nothing is being watched.
		return "version: 1, num_sub_status: 2\n" +
			"@0: state: IDLE, time elapsed: 0ms, chanspec: none, chanspec last cleared: none, sub type: 0x00\n" +
			"@1: state: IDLE, time elapsed: 0ms, chanspec: none, chanspec last cleared: none, sub type: 0x01\n"
	}
	state := r.DFSState
	if state == "In-Service Monitoring" {
		state += "(ISM)"
	}
	return "version: 1, num_sub_status: 2\n" +
		fmt.Sprintf("@0: state: %s, time elapsed: 3150ms, chanspec: %s, chanspec last cleared: %s, sub type: 0x00\n", state, spec, spec) +
		"@1: state: IDLE, time elapsed: 0ms, chanspec: none, chanspec last cleared: none, sub type: 0x01\n"
}

func wlCounters(r *Radio) string {
	var deauth, clients uint64
	for _, s := range r.Stations() {
		clients++
		deauth += s.RetriesExhausted / 50
	}
	per := 0.0
	if r.PacketsSent > 0 {
		per = 100 * float64(r.Retransmissions) / float64(r.PacketsSent+r.Retransmissions)
	}
	var w strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&w, format+"\n", args...) }
	p("counters_version 30")
	p("datalen 1340")
	p("Slice_index: 0")
	p("reinitreason_counts: ")
	p("reinit 0 reset 0 pciereset 0 cfgrestore 0 dma_hang 0 ampdu_wds 0 ")
	p("txframe %d txbyte %d txretrans %d txlost 0 txfail %d txchanrej 0 ", r.PacketsSent, r.BytesSent, r.Retransmissions, r.ErrorsSent)
	p("txdatamcast 0 txdatabcast 0 ")
	p("tbtt %d p2p_tbtt 0 p2p_tbtt_miss 0 ", r.PacketsSent/8)
	p("rxframe %d rxbyte %d rxerror %d ", r.PacketsReceived, r.BytesReceived, r.ErrRx)
	p("txdropped 0 txprshort 0 txdmawar 0 txnobuf 0 txnoassoc 0 txchit %d txcmiss 0 ", r.PacketsSent)
	p("txserr 0 txphyerr 0 txphycrs 0 txerror %d txexptime 0 ", r.ErrorsSent)
	p("d11_txfrag %d d11_txmulti 0 d11_txbcast 0 d11_txretry 0 d11_txretrie 0 ", r.PacketsSent)
	p("d11_txrts 0 d11_txnocts 0 d11_txnoack 0 d11_txfrmsnt %d ", r.PacketsSent)
	p("rxdropped 0 rxcrc %d rxnobuf 0 rxnondata 0 rxbadds 0 rxbadcm 0 rxdup 0 rxfragerr 0 ", r.BadFCS)
	p("rxrunt 0 rxgiant 0 rxnoscb 0 rxbadproto 0 rxbadsrcmac 0 rxrtry 0 ")
	p("d11_rxfrag %d d11_rxmulti 0 d11_rxbcast 0 d11_rxundec 0 ", r.PacketsReceived)
	p("rxctl 0 rxbadda 0 rxfilter 0 rxuflo: 0 0 0 0 0 0 ")
	p("")
	p("tkipmicfaill 0 tkipicverr 0 tkipcntrmsr 0 ")
	p("tkipreplay 0 ccmpfmterr 0 ccmpreplay 0 ")
	p("ccmpundec 0 fourwayfail 0 wepundec 0 ")
	p("wepicverr 0 decsuccess %d rxundec 0 ", r.PacketsReceived)
	p("")
	p("txbar 0 txpspoll 0 rxbar 0 rxpspoll 0 ")
	p("txnull 0 txqosnull 0 rxnull 0 rxqosnull 0 ")
	p("txassocreq 0 txreassocreq 0 txdisassoc 0 txassocrsp %d txreassocrsp 0 ", clients)
	p("txauth %d txdeauth %d txprobereq 0 txprobersp 0 txaction 0 ", clients, deauth)
	p("rxassocreq %d rxreassocreq 0 rxdisassoc 0 rxassocrsp 0 rxreassocrsp 0 ", clients)
	p("rxauth %d rxauth_req_ignored 0 rxauth_req_denied 0 rxdeauth 0 rxprobereq 0 rxprobersp 0 rxaction 0 ", clients)
	p("txallfrm %d txbcnfrm 0 txrtsfrm 0 txctsfrm 0 txackfrm 0 txback 0 txdnlfrm 0 ", r.PacketsSent)
	p("txampdu 0 txmpdu %d txucast %d rxrsptmout 0 txinrtstxop 0 txrtsfail 0 ", r.PacketsSent, r.PacketsSent)
	p("txper_ucastdt %.1f%% txper_rts 0.0%%", per)
	p("txfunfl: 0 0 0 0 0 0 txtplunfl: 0 txphyerror 0 ")
	p("")
	p("rxstrt %d rxbadplcp %d rxcrsglitch %d rxtoolate 0 rxnodelim 0 ", r.PacketsReceived+r.BadFCS, r.BadPLCP, r.Glitch)
	p("rxbadfcs %d rxfrmtoolong 0 rxfrmtooshrt 0 rxanyerr 0 ", r.BadFCS)
	return w.String()
}

func wlChanInfo(r *Radio) string {
	band := "5G"
	if r.Band == "2.4G" {
		band = "2G"
	}
	// The channels of the wider channel in use have been watched for
	// radar already, so the radio may send on them.
	lo := centre(r.Channel, r.Width) - 2*(r.Width/20-1)
	hi := lo + 4*(r.Width/20-1)
	var w strings.Builder
	for _, c := range r.Channels {
		fmt.Fprintf(&w, "Channel %d\t%s Band", c, band)
		if r.RadarChannels[c] {
			w.WriteString(", RADAR Sensitive")
			if c < lo || c > hi {
				w.WriteString(", Passive")
			}
		}
		w.WriteString("\n")
	}
	return w.String()
}

// neighbour is one network a scan heard.
type neighbour struct {
	SSID, BSSID string
	Channel     int
	Signal      int
}

// neighbours are the networks a radio's last scan heard: as many on each
// channel as the tree counts there, each with an address and a signal
// that stay the same from one read to the next.
func neighbours(r *Radio) []neighbour {
	var out []neighbour
	for _, sc := range r.Scan {
		for i := 0; i < sc.Neighbours; i++ {
			seed := hash(fmt.Sprintf("%d/%d/%d", r.Index, sc.Channel, i))
			out = append(out, neighbour{
				SSID:    fmt.Sprintf("NEIGHBOUR-%02d", len(out)+1),
				BSSID:   fmt.Sprintf("02:00:00:%02x:%02x:%02x", r.Index, sc.Channel, i+1),
				Channel: sc.Channel,
				Signal:  -55 - int(seed%35),
			})
		}
	}
	return out
}

func (e *Engine) acs(h *Home, args []string) Result {
	ifname := "wl0"
	for len(args) >= 2 && args[0] == "-i" {
		ifname, args = args[1], args[2:]
	}
	b := e.bss(h, ifname)
	if b == nil {
		return fail(1, "acs_cli2: %s: no such interface", ifname)
	}
	r := b.Radio
	switch strings.Join(args, " ") {
	case "-R":
		return ok(e.acsReport(h, r))
	case "dump scanresults":
		var w strings.Builder
		found := neighbours(r)
		for _, n := range found {
			kind := "802.11A"
			if r.Band == "2.4G" {
				kind = "802.11G"
			}
			fmt.Fprintf(&w, "SSID: \"%s\"\nBSSID: %s        chanspec: 0x%04x\nRSSI: %d dBm   Type: %s\ntimestamp: %d\n",
				n.SSID, upperMAC(n.BSSID), chanspecHex(n.Channel, 20), n.Signal, kind, e.now().Unix()-int64(hash(n.BSSID)%300))
		}
		fmt.Fprintf(&w, "do_dump_scan_results ifname:%s bss count is:%d\n", ifname, len(found))
		return ok(w.String())
	case "dump chanim":
		var w strings.Builder
		fmt.Fprintf(&w, "Chanim Stats: version: 4, count: %d\n", len(r.Scan))
		w.WriteString("chanspec tx   inbss   obss   nocat   nopkt   doze   txop   goodtx  badtx  glitch   badplcp  knoise  timestamp\n")
		for _, sc := range r.Scan {
			spec := fmt.Sprintf("0x%04x", chanspecHex(sc.Channel, 20))
			stamp := fmt.Sprintf("%d\n", h.Uptime.Milliseconds()%(1<<30)-int64(hash(spec)%60000))
			if sc.Channel == r.Channel {
				w.WriteString(chanimRow(spec, r.Tx, r.InBSS, r.OBSS, r.NoCat, r.Idle(), r.Noise, stamp, false))
				continue
			}
			// Away from its own channel a radio hears only other
			// networks and whatever is not Wi-Fi.
			nocat := int(hash(spec) % 3)
			obss := max(0, sc.Busy-nocat)
			w.WriteString(chanimRow(spec, 0, 0, obss, nocat, 100-obss-nocat, sc.Noise, stamp, false))
		}
		return ok(w.String())
	}
	return fail(1, "acs_cli2: unknown command")
}

// acsTrigger is why the channel daemon says it moved.
func acsTrigger(reason string) string {
	switch reason {
	case "Initial":
		return "INIT"
	case "Interference":
		return "TXOP"
	case "DFS":
		return "DFS-REENTRY"
	}
	return strings.ToUpper(reason)
}

func (e *Engine) acsReport(h *Home, r *Radio) string {
	now := e.now()
	boot := now.Add(-h.Uptime)
	// The daemon numbers its ticks from when it started. Its record
	// reaches back before then, so the first entry is tick 0.
	start := boot
	if len(r.Changes) > 0 && r.Changes[0].At.Before(start) {
		start = r.Changes[0].At
	}
	var w strings.Builder
	fmt.Fprintf(&w, "[ info ]\ntime: %s\n \nacsd version: 2\nacsd ticks: %d\nacsd poll_interval: 1 seconds\n",
		now.UTC().Format(time.ANSIC), int(now.Sub(start).Seconds()))
	names := make([]string, 0, len(h.Radios))
	for _, x := range h.Radios {
		names = append(names, e.Family.radioName(x))
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	for _, n := range names {
		fmt.Fprintf(&w, "ifname: %s, mode: auto\n", n)
	}
	name := e.Family.radioName(r)
	fmt.Fprintf(&w, "\n[ %s: dump acs_record ]\n", name)
	w.WriteString("Ticks(s)  Timestamp(s)  ACS-Trigger  ChanSpec    BG-Noise  CCA-Count  Idle\n")
	for i, c := range r.Changes {
		noise, cca, idle := r.Noise, 1, r.Idle()
		if i == 0 {
			noise, cca, idle = 0, 0, 0
		}
		fmt.Fprintf(&w, "%8d%14d%13s  %-12s%8d%11d  %d\n", int(c.At.Sub(start).Seconds()), c.At.Unix(),
			acsTrigger(c.Reason), chanspec(c.Channel, r.Width), noise, cca, idle)
	}
	cmds := int(now.Sub(start).Seconds()) / 3
	fmt.Fprintf(&w, "[ %s: dump acsd_stats ]\nACSD stats:\nTotal cmd: %d, Valid cmd: %d\nTotal events: %d, Valid events: %d\n",
		name, cmds, cmds, cmds/6, cmds/6)
	return w.String()
}
