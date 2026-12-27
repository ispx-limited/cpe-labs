package chipset

import (
	"hash/fnv"
	"math"
)

// phy is the 802.11 generation a client's frames are sent in.
type phy int

const (
	phyHT phy = iota
	phyVHT
	phyHE
)

func (s *Station) mode() phy {
	switch s.Standard {
	case "ax", "be":
		return phyHE
	case "ac":
		return phyVHT
	}
	return phyHT
}

// maxMCS is the highest MCS index of one spatial stream.
func (m phy) maxMCS(width int) int {
	switch m {
	case phyHE:
		return 11
	case phyVHT:
		// 802.11ac has no MCS 9 in 20 MHz for one or two streams.
		if width == 20 {
			return 8
		}
		return 9
	}
	return 7
}

// bitsPerSymbol is the data bits one subcarrier carries at each MCS:
// the modulation's bits times the coding rate.
var bitsPerSymbol = []float64{0.5, 1, 1.5, 2, 3, 4, 4.5, 5, 6, 20.0 / 3, 7.5, 25.0 / 3}

// rate is the PHY rate in kbps of a transmission, by the 802.11 formula:
// data subcarriers times bits per subcarrier times streams, over the
// symbol's length with its guard interval.
func rate(m phy, mcs, nss, width int, shortGI bool) int {
	mcs = min(max(mcs, 0), m.maxMCS(width))
	var carriers, symbol float64
	if m == phyHE {
		carriers = map[int]float64{20: 234, 40: 468, 80: 980, 160: 1960}[width]
		symbol = 12.8 + 0.8
	} else {
		carriers = map[int]float64{20: 52, 40: 108, 80: 234, 160: 468}[width]
		symbol = 4.0
		if shortGI {
			symbol = 3.6
		}
	}
	if m == phyHT && width > 40 {
		carriers = 108
	}
	return int(math.Round(carriers * bitsPerSymbol[mcs] * float64(nss) / symbol * 1000))
}

// rxMCS is the MCS a client sends at: a step or two under what the
// gateway sends to it, since a client transmits with less power. Which
// of the two is fixed for a client.
func (s *Station) rxMCS() int {
	return max(0, s.TxMCS-1-int(hash(s.MAC)%2))
}

// frequency is a channel's centre frequency in MHz.
func frequency(channel int) int {
	switch {
	case channel == 14:
		return 2484
	case channel <= 13:
		return 2407 + 5*channel
	}
	return 5000 + 5*channel
}

// centre is the centre channel of the wider channel that a primary
// 20 MHz channel belongs to.
func centre(channel, width int) int {
	if channel <= 14 {
		if width == 40 {
			if channel <= 7 {
				return channel + 2
			}
			return channel - 2
		}
		return channel
	}
	span := width / 20
	if span <= 1 {
		return channel
	}
	// 5 GHz blocks start at 36 and at 149: 36-48, 52-64, 100-112,
	// 149-161.
	first := 36
	if channel >= 149 {
		first = 149
	}
	block := (channel - first) / (4 * span)
	return first + block*4*span + 2*(span-1)
}

// sideband is the place of a primary channel in its wider channel, from
// the lowest 20 MHz up.
func sideband(channel, width int) int {
	return (channel - (centre(channel, width) - 2*(width/20-1))) / 4
}

func hash(s string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return h.Sum32()
}

// chains is a signal spread over a radio's receive chains: each a little
// under the combined figure, by an amount fixed for the client.
func chains(mac string, signal, n int) []int {
	out := make([]int, n)
	seed := hash(mac)
	for i := range out {
		out[i] = signal - int(seed>>(4*uint(i))&0x7)
	}
	// One chain hears the client as well as all of them together.
	out[int(seed>>20)%n] = signal
	return out
}
