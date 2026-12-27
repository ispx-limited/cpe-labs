package chipset

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ispx-limited/cpe-labs/internal/testgolden"
)

// tree is a small home: a 2.4 GHz radio with one network and an 802.11n
// client, and a 5 GHz radio on a radar channel with a client network and
// a backhaul network that an extender is on. Vendor extensions carry two
// different prefixes, as two vendors' would.
func tree() map[string]string {
	t := map[string]string{
		"Device.DeviceInfo.SerialNumber": "TEST0001",
		"Device.DeviceInfo.UpTime":       "86400",
	}
	set := func(base string, kv ...string) {
		for i := 0; i < len(kv); i += 2 {
			t[base+kv[i]] = kv[i+1]
		}
	}
	set("Device.DeviceInfo.TemperatureStatus.TemperatureSensor.1.", "Name", "radio1", "Value", "48")
	set("Device.DeviceInfo.TemperatureStatus.TemperatureSensor.2.", "Name", "radio2", "Value", "56")
	set("Device.WiFi.Radio.1.", "Name", "radio1", "OperatingFrequencyBand", "2.4GHz", "Channel", "6",
		"CurrentOperatingChannelBandwidth", "20MHz", "PossibleChannels", "1-13", "Stats.Noise", "-89",
		"Stats.BytesSent", "5000000", "Stats.BytesReceived", "900000", "Stats.PacketsSent", "4000",
		"Stats.PacketsReceived", "1500", "Stats.ErrorsSent", "3", "Stats.ErrorsReceived", "9",
		"Stats.PLCPErrorCount", "70", "Stats.FCSErrorCount", "310", "X_00005E_NoCategory", "4",
		"X_00005E_Glitch", "800", "X_00005E_Retransmissions", "420", "X_00005E_TxChains", "2", "X_00005E_RxChains", "2",
		"X_00005E_ChannelChange.1.Time", "2026-12-01T10:00:00Z", "X_00005E_ChannelChange.1.Channel", "1",
		"X_00005E_ChannelChange.1.Reason", "Initial",
		"X_00005E_ChannelChange.2.Time", "2026-12-02T03:30:00Z", "X_00005E_ChannelChange.2.Channel", "6",
		"X_00005E_ChannelChange.2.Reason", "Interference")
	set("Device.WiFi.Radio.2.", "Name", "radio2", "OperatingFrequencyBand", "5GHz", "Channel", "100",
		"CurrentOperatingChannelBandwidth", "80MHz", "PossibleChannels", "36-64,100-112", "Stats.Noise", "-93",
		"Stats.BytesSent", "90000000", "Stats.BytesReceived", "12000000", "Stats.PacketsSent", "70000",
		"Stats.PacketsReceived", "21000", "Stats.ErrorsSent", "5", "Stats.ErrorsReceived", "14",
		"Stats.PLCPErrorCount", "40", "Stats.FCSErrorCount", "150", "X_ABCDEF_NoCategory", "1",
		"X_ABCDEF_Glitch", "300", "X_ABCDEF_Retransmissions", "2100", "X_ABCDEF_TxChains", "4", "X_ABCDEF_RxChains", "4",
		"X_ABCDEF_DFSState", "In-Service Monitoring", "X_ABCDEF_RadarChannels", "52-64,100-112",
		"X_ABCDEF_ChannelChange.1.Time", "2026-12-01T10:00:00Z", "X_ABCDEF_ChannelChange.1.Channel", "36",
		"X_ABCDEF_ChannelChange.1.Reason", "Initial",
		"X_ABCDEF_ChannelChange.2.Time", "2026-12-02T11:15:00Z", "X_ABCDEF_ChannelChange.2.Channel", "100",
		"X_ABCDEF_ChannelChange.2.Reason", "DFS")
	de := "Device.WiFi.DataElements.Network.Device.1.Radio."
	set(de+"1.", "Transmit", "25", "ReceiveSelf", "13", "ReceiveOther", "77")
	set(de+"2.", "Transmit", "51", "ReceiveSelf", "20", "ReceiveOther", "26")
	for i, c := range []struct{ ch, n, util int }{{1, 4, 90}, {6, 2, 60}, {11, 0, 12}} {
		set(fmt.Sprintf("%s1.ScanResult.1.OpClassScan.1.ChannelScan.%d.", de, i+1),
			"Channel", fmt.Sprint(c.ch), "NeighborBSSNumberOfEntries", fmt.Sprint(c.n), "Utilization", fmt.Sprint(c.util), "Noise", "42")
	}
	for i, c := range []struct{ ch, n, util int }{{36, 1, 40}, {52, 0, 8}, {100, 1, 30}} {
		set(fmt.Sprintf("%s2.ScanResult.1.OpClassScan.1.ChannelScan.%d.", de, i+1),
			"Channel", fmt.Sprint(c.ch), "NeighborBSSNumberOfEntries", fmt.Sprint(c.n), "Utilization", fmt.Sprint(c.util), "Noise", "36")
	}
	set("Device.WiFi.SSID.1.", "SSID", "Home", "LowerLayers", "Device.WiFi.Radio.1", "Status", "Up",
		"X_00005E_Role", "Fronthaul-BSS", "X_00005E_MultiAP", "0x1")
	set("Device.WiFi.SSID.2.", "SSID", "Home", "LowerLayers", "Device.WiFi.Radio.2", "Status", "Up",
		"X_00005E_Role", "Fronthaul-BSS", "X_00005E_MultiAP", "0x1")
	set("Device.WiFi.SSID.3.", "SSID", "Home-backhaul", "LowerLayers", "Device.WiFi.Radio.2.", "Status", "Up",
		"X_00005E_Role", "Backhaul-BSS", "X_00005E_MultiAP", "0x2")
	for i, mode := range []string{"WPA2-Personal", "WPA3-Personal-Transition", "WPA3-Personal"} {
		set(fmt.Sprintf("Device.WiFi.AccessPoint.%d.", i+1), "SSIDReference", fmt.Sprintf("Device.WiFi.SSID.%d", i+1),
			"Security.ModeEnabled", mode)
	}
	station := func(ap, n int, mac, standard string, signal, mcs, nss, air int, extra ...string) {
		base := fmt.Sprintf("Device.WiFi.AccessPoint.%d.AssociatedDevice.%d.", ap, n)
		set(base, "MACAddress", mac, "OperatingStandard", standard, "SignalStrength", fmt.Sprint(signal),
			"X_00005E_TxMCS", fmt.Sprint(mcs), "X_00005E_TxNSS", fmt.Sprint(nss), "X_00005E_MaxMCS", "11,11",
			"X_00005E_AirtimeUse", fmt.Sprint(air), "X_00005E_IdleSeconds", "3", "X_00005E_ConnectedSeconds", "7200",
			"Retransmissions", "4", "Stats.BytesSent", "4000000", "Stats.BytesReceived", "700000",
			"Stats.PacketsSent", "3200", "Stats.PacketsReceived", "900", "Stats.RetransCount", "160",
			"Stats.FailedRetransCount", "2", "Stats.ErrorsSent", "1", "Stats.ErrorsReceived", "0",
			"X_00005E_Capabilities", "WME N_CAP HE_CAP AMPDU AMSDU")
		set(base, extra...)
	}
	// The profile's client addresses end in an octet of one digit.
	station(1, 1, "02:5e:01:01:00:1", "n", -67, 6, 2, 9)
	station(2, 1, "02:5e:01:02:00:1", "ax", -52, 10, 2, 12)
	station(2, 2, "02:5e:01:02:00:2", "ac", -71, 5, 1, 3)
	station(2, 3, "02:5e:01:02:00:3", "ax", -60, 9, 2, 5, "Active", "false")
	station(3, 1, "02:5e:01:03:00:1", "ax", -58, 9, 4, 20, "X_00005E_Capabilities", "WME N_CAP HE_CAP AMPDU AMSDU DWDS_ACTIVE MAP")
	return t
}

var clock = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func engine(f Family, t map[string]string, log *bytes.Buffer) (*Engine, *time.Time) {
	now := clock
	e := &Engine{
		Family: f,
		Tree:   func() (map[string]string, error) { return t, nil },
		Now:    func() time.Time { return now },
	}
	if log != nil {
		e.Log = log
	}
	return e, &now
}

func TestLoadReadsRadiosNetworksAndClients(t *testing.T) {
	h, err := Load(tree())
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Radios) != 2 || len(h.BSSes) != 3 {
		t.Fatalf("got %d radios and %d networks, want 2 and 3", len(h.Radios), len(h.BSSes))
	}
	r := h.Radios[1]
	if r.Band != "5G" || r.Channel != 100 || r.Width != 80 || r.Noise != -93 || r.Temperature != 56 || r.TxChains != 4 {
		t.Errorf("5 GHz radio read as %+v", r)
	}
	// 51, 20 and 26 of 255, and the extension under another vendor's
	// prefix.
	if r.Tx != 20 || r.InBSS != 8 || r.OBSS != 10 || r.NoCat != 1 {
		t.Errorf("airtime tx %d inbss %d obss %d nocat %d", r.Tx, r.InBSS, r.OBSS, r.NoCat)
	}
	if !r.RadarChannels[100] || r.RadarChannels[36] {
		t.Errorf("radar channels %v", r.RadarChannels)
	}
	if got := len(r.BSSes); got != 2 {
		t.Fatalf("5 GHz radio has %d networks, want 2", got)
	}
	// One of the three clients of the 5 GHz client network is away.
	if got := len(r.BSSes[0].Stations); got != 2 {
		t.Errorf("%d clients on the 5 GHz network, want 2", got)
	}
	if mac := h.BSSes[0].Stations[0].MAC; mac != "02:5e:01:01:00:01" {
		t.Errorf("MAC %q, want every octet as two digits", mac)
	}
	if !r.BSSes[1].Stations[0].Backhaul {
		t.Error("the extender is not on a backhaul network")
	}
}

func TestAirtimeNeverAddsUpToMoreThanAllOfIt(t *testing.T) {
	raw := tree()
	de := "Device.WiFi.DataElements.Network.Device.1.Radio.1."
	raw[de+"Transmit"], raw[de+"ReceiveSelf"], raw[de+"ReceiveOther"] = "150", "100", "200"
	raw["Device.WiFi.Radio.1.X_00005E_NoCategory"] = "30"
	h, err := Load(raw)
	if err != nil {
		t.Fatal(err)
	}
	r := h.Radios[0]
	if sum := r.Tx + r.InBSS + r.OBSS + r.NoCat; sum > 100 {
		t.Errorf("shares add up to %d", sum)
	}
	if r.Tx != 59 {
		t.Errorf("tx %d: the radio's own sending gives way to nothing", r.Tx)
	}
}

func TestRatesFollowTheStandardsTables(t *testing.T) {
	for _, c := range []struct {
		m               phy
		mcs, nss, width int
		short           bool
		kbps            int
	}{
		{phyHT, 7, 1, 20, true, 72222},
		{phyHT, 7, 2, 20, true, 144444},
		{phyHT, 7, 2, 40, false, 270000},
		{phyVHT, 9, 1, 80, true, 433333},
		{phyVHT, 9, 2, 80, true, 866667},
		{phyHE, 11, 1, 20, true, 143382},
		{phyHE, 11, 2, 80, true, 1200980},
		{phyHE, 0, 1, 80, true, 36029},
	} {
		if got := rate(c.m, c.mcs, c.nss, c.width, c.short); got != c.kbps {
			t.Errorf("rate(%v mcs %d nss %d %d MHz) = %d, want %d", c.m, c.mcs, c.nss, c.width, got, c.kbps)
		}
	}
}

func TestChannelsAndChanspecs(t *testing.T) {
	for _, c := range []struct {
		channel, width, centre, hex int
		text                        string
	}{
		{6, 20, 6, 0x1006, "6"},
		{36, 20, 36, 0xd024, "36"},
		{36, 40, 38, 0xd826, "36l"},
		{40, 40, 38, 0xd926, "40u"},
		{100, 80, 106, 0xe06a, "100/80"},
		{104, 80, 106, 0xe16a, "104/80"},
		{149, 80, 155, 0xe09b, "149/80"},
		{36, 160, 50, 0xe832, "36/160"},
	} {
		if got := centre(c.channel, c.width); got != c.centre {
			t.Errorf("centre(%d, %d) = %d, want %d", c.channel, c.width, got, c.centre)
		}
		if got := chanspecHex(c.channel, c.width); got != c.hex {
			t.Errorf("chanspecHex(%d, %d) = %#x, want %#x", c.channel, c.width, got, c.hex)
		}
		if got := chanspec(c.channel, c.width); got != c.text {
			t.Errorf("chanspec(%d, %d) = %q, want %q", c.channel, c.width, got, c.text)
		}
	}
	if frequency(1) != 2412 || frequency(14) != 2484 || frequency(36) != 5180 || frequency(149) != 5745 {
		t.Error("a channel's frequency is wrong")
	}
}

// Every command of a family, as text. The layout is what an agent's
// parser is written against, so a change to it is deliberate or a bug.
func TestCommandOutput(t *testing.T) {
	commands := map[Family][][]string{
		BroadcomWL: {
			{"wl", "-i", "wl1", "sta_info", "all"}, {"wl", "-i", "wl0", "sta_info", "all"}, {"wl", "-i", "wl1.1", "sta_info", "all"},
			{"wl", "-i", "wl1.1", "map"}, {"wl", "-i", "wl1.1", "ssid"}, {"wl", "-i", "wl1", "wpa_auth"}, {"wl", "-i", "wl1", "bss"},
			{"wl", "-i", "wl1", "bs_data"}, {"wl", "-i", "wl1", "chanim_stats"}, {"wl", "-i", "wl1", "dfs_status_all"},
			{"wl", "-i", "wl0", "dfs_status_all"}, {"wl", "-i", "wl1", "counters"}, {"wl", "-i", "wl1", "phy_tempsense"},
			{"wl", "-i", "wl1", "txchain"}, {"wl", "-i", "wl0", "rxchain"}, {"wl", "-i", "wl1", "chan_info"},
			{"acs_cli2", "-i", "wl1", "-R"}, {"acs_cli2", "-i", "wl0", "dump", "scanresults"}, {"acs_cli2", "-i", "wl0", "dump", "chanim"},
		},
		QualcommIW: {
			{"iw", "dev"}, {"iw", "dev", "phy1-ap0", "info"}, {"iw", "dev", "phy1-ap0", "survey", "dump"},
			{"iw", "dev", "phy0-ap0", "station", "dump"}, {"iw", "dev", "phy1-ap0", "station", "dump"},
			{"iw", "dev", "phy1-ap1", "station", "dump"}, {"iw", "dev", "phy0-ap0", "scan", "dump"},
			{"iw", "dev", "phy1-ap0", "scan", "dump"}, {"iw", "phy", "phy1", "channels"}, {"iw", "phy", "phy0", "info"},
			{"hostapd_cli", "-i", "phy1-ap0", "get_config"}, {"hostapd_cli", "-i", "phy1-ap1", "get_config"},
			{"hostapd_cli", "-i", "phy0-ap0", "get_config"},
		},
	}
	for _, f := range Families {
		e, _ := engine(f, tree(), nil)
		var out bytes.Buffer
		for _, c := range commands[f] {
			r := e.Run(c[0], c[1:])
			if r.Code != 0 || r.Stderr != "" {
				t.Errorf("%s: exit %d, %q", strings.Join(c, " "), r.Code, r.Stderr)
			}
			fmt.Fprintf(&out, "$ %s\n%s", strings.Join(c, " "), r.Stdout)
		}
		testgolden.Compare(t, string(f)+".golden", out.Bytes())
	}
}

func TestAWrongInterfaceOrCommandFails(t *testing.T) {
	for _, c := range []struct {
		f    Family
		args []string
		code int
	}{
		{BroadcomWL, []string{"wl", "-i", "wl7", "bss"}, 1},
		{BroadcomWL, []string{"wl", "-i", "wl0", "scan"}, 1},
		{BroadcomWL, []string{"iw", "dev"}, 127},
		{QualcommIW, []string{"iw", "dev", "wlan0", "info"}, 237},
		{QualcommIW, []string{"iw", "dev", "phy0-ap0", "scan"}, 1},
		{QualcommIW, []string{"wl", "-i", "wl0", "bss"}, 127},
		{QualcommIW, []string{"hostapd_cli", "-i", "wlan0", "get_config"}, 255},
		{QualcommIW, []string{"hostapd_cli", "-i", "phy0-ap0", "status"}, 255},
	} {
		e, _ := engine(c.f, tree(), nil)
		r := e.Run(c.args[0], c.args[1:])
		if r.Code != c.code || r.Stdout != "" || r.Stderr == "" {
			t.Errorf("%s on %s: exit %d, stdout %q, stderr %q; want exit %d and only an error",
				strings.Join(c.args, " "), c.f, r.Code, r.Stdout, r.Stderr, c.code)
		}
	}
}

// field is the number after a label on a line of iw's output.
func field(t *testing.T, out, label string) int {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), label); ok {
			var n int
			if _, err := fmt.Sscan(strings.TrimSpace(rest), &n); err != nil {
				t.Fatalf("%q: %v", line, err)
			}
			return n
		}
	}
	t.Fatalf("no %q in:\n%s", label, out)
	return 0
}

func TestCountersOnlyGrowAndKeepTheirOrder(t *testing.T) {
	raw := tree()
	e, now := engine(QualcommIW, raw, nil)
	inUse := func() string {
		out := e.Run("iw", []string{"dev", "phy1-ap0", "survey", "dump"}).Stdout
		_, after, found := strings.Cut(out, "[in use]")
		if !found {
			t.Fatalf("no channel in use in:\n%s", out)
		}
		block, _, _ := strings.Cut(after, "Survey data")
		return block
	}
	first := inUse()
	*now = now.Add(time.Minute)
	// The channel gets busier between the two readings.
	raw["Device.WiFi.DataElements.Network.Device.1.Radio.2.ReceiveOther"] = "128"
	second := inUse()

	for _, label := range []string{"channel active time:", "channel busy time:", "channel receive time:", "channel transmit time:"} {
		if a, b := field(t, first, label), field(t, second, label); b <= a {
			t.Errorf("%s went from %d to %d", label, a, b)
		}
	}
	for _, out := range []string{first, second} {
		active, busy := field(t, out, "channel active time:"), field(t, out, "channel busy time:")
		rx, tx := field(t, out, "channel receive time:"), field(t, out, "channel transmit time:")
		if busy > active || rx+tx > busy {
			t.Errorf("active %d, busy %d, receive %d, transmit %d", active, busy, rx, tx)
		}
	}
	// A minute at 20% sending and 8% + 50% receiving.
	if got := field(t, second, "channel active time:") - field(t, first, "channel active time:"); got != 60000 {
		t.Errorf("active time grew by %d ms in a minute", got)
	}
	if got := field(t, second, "channel transmit time:") - field(t, first, "channel transmit time:"); got != 12000 {
		t.Errorf("transmit time grew by %d ms, want 12000", got)
	}
	if got := field(t, second, "channel receive time:") - field(t, first, "channel receive time:"); got != 34800 {
		t.Errorf("receive time grew by %d ms, want 34800", got)
	}
}

func TestBsDataMeasuresFromTheLastRead(t *testing.T) {
	raw := tree()
	e, now := engine(BroadcomWL, raw, nil)
	first := e.Run("wl", []string{"-i", "wl1", "bs_data"}).Stdout
	if !strings.Contains(first, "02:5E:01:02:00:01        0.0        0.0") {
		t.Errorf("a first read has nothing to measure from:\n%s", first)
	}
	*now = now.Add(time.Minute)
	// 15 MB to one client in the minute: 2 Mbit/s.
	raw["Device.WiFi.AccessPoint.2.AssociatedDevice.1.Stats.BytesSent"] = "19000000"
	second := e.Run("wl", []string{"-i", "wl1", "bs_data"}).Stdout
	if !strings.Contains(second, "02:5E:01:02:00:01     1080.9        2.0      12.0%     100.0%       4.0%    80    10     2") {
		t.Errorf("second read:\n%s", second)
	}
}

func TestAClientThatLeavesIsLogged(t *testing.T) {
	for f, want := range map[Family]string{
		BroadcomWL: "2026-12-03T12:01:00.000+00:00 gateway hostapd:  daemon:info wl1: STA 02:5e:01:02:00:02 IEEE 802.11: disassociated\n",
		QualcommIW: "Thu Dec  3 12:01:00 2026 daemon.info hostapd: phy1-ap0: STA 02:5e:01:02:00:02 IEEE 802.11: disassociated\n",
	} {
		raw := tree()
		var log bytes.Buffer
		e, now := engine(f, raw, &log)
		if err := e.Tick(); err != nil {
			t.Fatal(err)
		}
		if log.Len() != 0 {
			t.Errorf("%s: logged before anyone left: %q", f, log.String())
		}
		*now = now.Add(time.Minute)
		raw["Device.WiFi.AccessPoint.2.AssociatedDevice.2.Active"] = "false"
		if err := e.Tick(); err != nil {
			t.Fatal(err)
		}
		if log.String() != want {
			t.Errorf("%s: log %q, want %q", f, log.String(), want)
		}
	}
}

func TestInterfacesAreNamedAsTheFamilyNamesThem(t *testing.T) {
	h, err := Load(tree())
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(BroadcomWL.Interfaces(h), " "); got != "wl0 wl1 wl1.1" {
		t.Errorf("broadcom-wl: %s", got)
	}
	if got := strings.Join(QualcommIW.Interfaces(h), " "); got != "phy0-ap0 phy1-ap0 phy1-ap1" {
		t.Errorf("qualcomm-iw: %s", got)
	}
}
