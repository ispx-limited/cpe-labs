package bulkdata

import (
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

// Report is one report entry: CollectionTime and the collected values, in
// the profile's ReportFormat.
type Report map[string]any

// Collect reads a profile's parameters into one report entry at now and
// returns the references that resolved to nothing.
//
// A reference that resolves to nothing is left out rather than failing the
// report (TR-157 A.3.2: the report carries what could be collected), which
// is what a real device's report looks like too.
func Collect(tree *paramtree.Tree, p *Profile, now time.Time) (Report, []string) {
	entry := Report{}
	var missing []string
	switch p.Timestamp {
	case TimestampNone:
	case TimestampISO8601:
		entry["CollectionTime"] = now.UTC().Format(time.RFC3339)
	default:
		entry["CollectionTime"] = now.Unix()
	}
	for _, ref := range p.Parameters {
		values := resolve(tree, ref.Reference)
		if len(values) == 0 {
			missing = append(missing, ref.Reference)
			continue
		}
		for _, kv := range values {
			if p.Format == FormatNameValuePair {
				key := kv.path
				// Name renames a single parameter; a search or partial path
				// yields several, which keep their own paths.
				if ref.Name != "" && len(values) == 1 && !strings.ContainsAny(ref.Reference, "*[") && !strings.HasSuffix(ref.Reference, ".") {
					key = ref.Name
				}
				entry[key] = kv.value
				continue
			}
			insertHierarchy(entry, kv.path, kv.value)
		}
	}
	return entry, missing
}

// Encode renders the JSON document of TR-157 A.3.5.2: an object whose
// "Report" member is the array of entries, oldest first.
func Encode(reports []Report) ([]byte, error) {
	return json.Marshal(map[string]any{"Report": reports})
}

type value struct{ path, value string }

// resolve expands one Reference into concrete (path, value) pairs: an
// exact path, a partial path (trailing ".") covering a subtree, or a
// search path with "*" or an expression.
func resolve(tree *paramtree.Tree, reference string) []value {
	var out []value
	for _, concrete := range tree.ExpandSearchPath(reference) {
		if strings.HasSuffix(concrete, ".") {
			_ = tree.Walk(concrete, -1, func(path string, v paramtree.Value) error {
				out = append(out, value{path, v.Raw})
				return nil
			})
			continue
		}
		if v, err := tree.Get(concrete); err == nil {
			out = append(out, value{concrete, v.Raw})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out
}

// insertHierarchy places a value under its path's object hierarchy, the
// ObjectHierarchy report format of TR-157 A.3.5.2.
func insertHierarchy(entry Report, path, v string) {
	segs := strings.Split(path, ".")
	node := map[string]any(entry)
	for _, seg := range segs[:len(segs)-1] {
		child, ok := node[seg].(map[string]any)
		if !ok {
			child = map[string]any{}
			node[seg] = child
		}
		node = child
	}
	node[segs[len(segs)-1]] = v
}
