package paramtree

import "strings"

// Instances lists the instance rows of a table, each as a partial path
// ending in ".": "Device.WiFi.SSID." gives "Device.WiFi.SSID.1." and so on.
// A missing table has none.
func (t *Tree) Instances(tablePath string) []string {
	if !strings.HasSuffix(tablePath, ".") {
		tablePath += "."
	}
	var out []string
	for _, name := range t.instanceNames(tablePath) {
		out = append(out, tablePath+name+".")
	}
	return out
}

// ExpandSearchPath resolves the "*" wildcards in a USP search path into the
// concrete paths that exist in the tree right now.
//
// TR-369 7.5.1 lets a controller address a whole table generically:
// "Device.LocalAgent.Controller.*." means every instance of the Controller
// table, without the controller first having to learn which instance numbers
// exist. This is not a nicety. A controller resolving which of the agent's
// known controllers is itself asks exactly that question before it can create
// a subscription, so an agent that treats "*" as a literal segment answers
// "invalid path" and subscription setup never gets off the ground.
//
// An expression segment ("[Alias==\"x\"]", TR-369 7.5.1 search expressions)
// stands for the instances whose parameters satisfy every term. It is what
// lets a controller name a row by a unique key it chose itself, before it
// has learned the instance number the agent assigned: an Add that creates
// "Device.BulkData.Profile." with an Alias and, in the same message, fills
// "Device.BulkData.Profile.[Alias==\"x\"].Parameter." depends on it. Terms
// are "Key==value" or "Key!=value", quoted or not, joined with "&&".
func (t *Tree) ExpandSearchPath(path string) []string {
	if !strings.ContainsAny(path, "*[") {
		return []string{path}
	}

	trailingDot := strings.HasSuffix(path, ".")
	segments := splitSearchPath(strings.TrimSuffix(path, "."))

	// Grow the set of concrete prefixes one segment at a time. A literal
	// segment appends to every prefix; a "*" or an expression fans each
	// prefix out across the instances that exist under it.
	prefixes := []string{""}
	for _, seg := range segments {
		var next []string
		for _, prefix := range prefixes {
			switch {
			case seg == "*":
				for _, inst := range t.instanceNames(prefix + ".") {
					next = append(next, prefix+"."+inst)
				}
			case strings.HasPrefix(seg, "["):
				terms, ok := parseSearchExpression(seg)
				if !ok {
					return nil
				}
				for _, inst := range t.instanceNames(prefix + ".") {
					if terms.match(t, prefix+"."+inst+".") {
						next = append(next, prefix+"."+inst)
					}
				}
			case prefix == "":
				next = append(next, seg)
			default:
				next = append(next, prefix+"."+seg)
			}
		}
		prefixes = next
		if len(prefixes) == 0 {
			return nil
		}
	}

	out := make([]string, 0, len(prefixes))
	for _, p := range prefixes {
		if trailingDot {
			p += "."
		}
		out = append(out, p)
	}
	return out
}

// instanceNames lists the numeric instance names directly under a table.
func (t *Tree) instanceNames(tablePath string) []string {
	children, err := t.Children(tablePath)
	if err != nil {
		return nil
	}
	var out []string
	for _, child := range children {
		name := lastSegment(child.Name)
		if isInstanceNumber(name) {
			out = append(out, name)
		}
	}
	return out
}

// splitSearchPath splits a path on "." while keeping an expression segment
// whole, since the value inside "[Reference==\"Device.X.Y\"]" carries dots
// of its own.
func splitSearchPath(path string) []string {
	var segs []string
	var cur strings.Builder
	depth := 0
	for _, r := range path {
		switch {
		case r == '[':
			depth++
			cur.WriteRune(r)
		case r == ']':
			if depth > 0 {
				depth--
			}
			cur.WriteRune(r)
		case r == '.' && depth == 0:
			segs = append(segs, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	segs = append(segs, cur.String())
	return segs
}

// searchTerm is one comparison inside an expression segment.
type searchTerm struct {
	key   string
	value string
	equal bool
}

type searchTerms []searchTerm

// parseSearchExpression reads "[Key==\"value\"&&Other!=x]". Anything it does
// not understand reports false, and the caller resolves the path to nothing:
// a controller should learn that its expression went unrecognised rather
// than have it silently match every instance.
func parseSearchExpression(seg string) (searchTerms, bool) {
	if !strings.HasPrefix(seg, "[") || !strings.HasSuffix(seg, "]") {
		return nil, false
	}
	body := seg[1 : len(seg)-1]
	if strings.TrimSpace(body) == "" {
		return nil, false
	}
	var terms searchTerms
	for _, raw := range strings.Split(body, "&&") {
		raw = strings.TrimSpace(raw)
		equal := true
		op := strings.Index(raw, "==")
		if op < 0 {
			op = strings.Index(raw, "!=")
			equal = false
		}
		if op <= 0 {
			return nil, false
		}
		key := strings.TrimSpace(raw[:op])
		value := strings.TrimSpace(raw[op+2:])
		if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
			value = value[1 : len(value)-1]
		}
		if key == "" {
			return nil, false
		}
		terms = append(terms, searchTerm{key: key, value: value, equal: equal})
	}
	return terms, true
}

// match reports whether the instance at instPath satisfies every term. A
// key the instance does not carry never matches, on either operator: an
// absent parameter is not "not equal", it is not there.
func (terms searchTerms) match(tree *Tree, instPath string) bool {
	for _, t := range terms {
		v, err := tree.Get(instPath + t.key)
		if err != nil {
			return false
		}
		if (v.Raw == t.value) != t.equal {
			return false
		}
	}
	return true
}

func lastSegment(path string) string {
	trimmed := strings.TrimSuffix(path, ".")
	if i := strings.LastIndex(trimmed, "."); i >= 0 {
		return trimmed[i+1:]
	}
	return trimmed
}

func isInstanceNumber(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
