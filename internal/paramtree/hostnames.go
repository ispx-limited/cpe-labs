package paramtree

import (
	"fmt"
	"math/rand" //nolint:gosec // naming, not security
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// HostNames is the profile's hostNames: block, what {cpe:hostname:KIND}
// draws from: for each kind of home device, the names that kind gives
// itself, so a fleet's LAN clients read like a real home's rather than
// "client-1". Kinds, names and their mix are the profile's, not the
// simulator's.
//
//	hostNames:
//	  lists:
//	    first:   [Olivia, Noah, Priya]
//	    samsung: [S23, S24, A54]
//	  kinds:
//	    android:
//	      - { pattern: "{first}-s-{samsung}", weight: 3 }
//	      - "Galaxy-{samsung}"
//	    laptop: ["DESKTOP-{ALNUM:7}", "{first}s-Air"]
//
// A pattern is literal text with placeholders: {LIST} picks from a named
// list; {hex:N} and {HEX:N} are N hex digits; {alnum:N} and {ALNUM:N} are
// N letters and digits; {num:A-B} is a number from A to B. A kind picks
// one of its patterns by weight, 1 when the entry is a bare string.
type HostNames struct {
	lists map[string][]string
	kinds map[string][]hostNamePattern
}

type hostNamePattern struct {
	weight int
	parts  []hostNamePart
}

// hostNamePart is literal text, or one placeholder.
type hostNamePart struct {
	literal string
	list    string
	chars   string
	n       int
	lo, hi  int
}

const (
	hexLower   = "0123456789abcdef"
	hexUpper   = "0123456789ABCDEF"
	alnumLower = "abcdefghijklmnopqrstuvwxyz0123456789"
	alnumUpper = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
)

var hostNameListRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

type rawHostNames struct {
	Lists map[string][]string                `yaml:"lists"`
	Kinds map[string][]rawHostNamePatternRow `yaml:"kinds"`
}

type rawHostNamePatternRow struct {
	Pattern string `yaml:"pattern"`
	Weight  int    `yaml:"weight"`
}

// UnmarshalYAML takes a bare string as a pattern of weight 1.
func (r *rawHostNamePatternRow) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		r.Pattern, r.Weight = n.Value, 1
		return nil
	}
	type plain rawHostNamePatternRow
	return n.Decode((*plain)(r))
}

func validateHostNames(raw *rawHostNames) (*HostNames, error) {
	h := &HostNames{lists: map[string][]string{}, kinds: map[string][]hostNamePattern{}}
	for name, values := range raw.Lists {
		if !hostNameListRE.MatchString(name) {
			return nil, fmt.Errorf("lists: %q is not a list name (a letter, then letters, digits or _)", name)
		}
		if len(values) == 0 {
			return nil, fmt.Errorf("lists.%s is empty", name)
		}
		h.lists[name] = values
	}
	if len(raw.Kinds) == 0 {
		return nil, fmt.Errorf("kinds is empty")
	}
	for kind, rows := range raw.Kinds {
		if kind == "" || strings.Contains(kind, ".") {
			return nil, fmt.Errorf("kinds: %q is not a kind (a dot in {cpe:hostname:KIND} only tells rows apart)", kind)
		}
		if len(rows) == 0 {
			return nil, fmt.Errorf("kinds.%s has no patterns", kind)
		}
		for i, row := range rows {
			if row.Weight == 0 {
				row.Weight = 1 // omitted
			}
			if row.Weight < 0 {
				return nil, fmt.Errorf("kinds.%s[%d]: weight %d is negative", kind, i, row.Weight)
			}
			parts, err := h.parse(row.Pattern)
			if err != nil {
				return nil, fmt.Errorf("kinds.%s[%d] %q: %w", kind, i, row.Pattern, err)
			}
			h.kinds[kind] = append(h.kinds[kind], hostNamePattern{weight: row.Weight, parts: parts})
		}
	}
	return h, nil
}

// parse splits a pattern into literal text and placeholders, checking each.
func (h *HostNames) parse(pattern string) ([]hostNamePart, error) {
	if pattern == "" {
		return nil, fmt.Errorf("empty pattern")
	}
	var parts []hostNamePart
	for s := pattern; s != ""; {
		i := strings.IndexByte(s, '{')
		if i < 0 {
			parts = append(parts, hostNamePart{literal: s})
			break
		}
		if i > 0 {
			parts = append(parts, hostNamePart{literal: s[:i]})
		}
		j := strings.IndexByte(s[i:], '}')
		if j < 0 {
			return nil, fmt.Errorf("unclosed {")
		}
		part, err := h.placeholder(s[i+1 : i+j])
		if err != nil {
			return nil, err
		}
		parts = append(parts, part)
		s = s[i+j+1:]
	}
	return parts, nil
}

func (h *HostNames) placeholder(spec string) (hostNamePart, error) {
	form, arg, hasArg := strings.Cut(spec, ":")
	if !hasArg {
		if _, ok := h.lists[spec]; !ok {
			return hostNamePart{}, fmt.Errorf("{%s}: no list of that name", spec)
		}
		return hostNamePart{list: spec}, nil
	}
	if form == "num" {
		a, b, ok := strings.Cut(arg, "-")
		lo, err1 := strconv.Atoi(a)
		hi, err2 := strconv.Atoi(b)
		if !ok || err1 != nil || err2 != nil || lo > hi {
			return hostNamePart{}, fmt.Errorf("{%s}: want {num:A-B} with A <= B", spec)
		}
		return hostNamePart{lo: lo, hi: hi}, nil
	}
	chars := map[string]string{"hex": hexLower, "HEX": hexUpper, "alnum": alnumLower, "ALNUM": alnumUpper}[form]
	if chars == "" {
		return hostNamePart{}, fmt.Errorf("{%s}: not a placeholder (a list name, hex, HEX, alnum, ALNUM or num)", spec)
	}
	n, err := strconv.Atoi(arg)
	if err != nil || n < 1 || n > 32 {
		return hostNamePart{}, fmt.Errorf("{%s}: want a length from 1 to 32", spec)
	}
	return hostNamePart{chars: chars, n: n}, nil
}

// Kinds lists the kinds the block names.
func (h *HostNames) Kinds() []string {
	out := make([]string, 0, len(h.kinds))
	for k := range h.kinds {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Name draws a host name for a device of kind from rng.
func (h *HostNames) Name(kind string, rng *rand.Rand) (string, error) {
	patterns := h.kinds[kind]
	if len(patterns) == 0 {
		return "", fmt.Errorf("hostNames has no kind %q (it has %s)", kind, strings.Join(h.Kinds(), ", "))
	}
	total := 0
	for _, p := range patterns {
		total += p.weight
	}
	r := rng.Intn(total)
	var chosen hostNamePattern
	for _, p := range patterns {
		if r < p.weight {
			chosen = p
			break
		}
		r -= p.weight
	}
	var b strings.Builder
	for _, part := range chosen.parts {
		switch {
		case part.list != "":
			values := h.lists[part.list]
			b.WriteString(values[rng.Intn(len(values))])
		case part.chars != "":
			for range part.n {
				b.WriteByte(part.chars[rng.Intn(len(part.chars))])
			}
		case part.literal != "":
			b.WriteString(part.literal)
		default:
			b.WriteString(strconv.Itoa(part.lo + rng.Intn(part.hi-part.lo+1)))
		}
	}
	return b.String(), nil
}
