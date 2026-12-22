package bulkdata

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

// Profile.{i}.Protocol values with a sender in this module.
const (
	ProtocolHTTP = "HTTP"
	ProtocolUSP  = "USPEventNotif"
)

// EncodingJSON is the only Profile.{i}.EncodingType produced.
const EncodingJSON = "JSON"

// JSONEncoding.ReportFormat and JSONEncoding.ReportTimestamp values.
const (
	FormatNameValuePair   = "NameValuePair"
	FormatObjectHierarchy = "ObjectHierarchy"
	TimestampUnixEpoch    = "Unix-Epoch"
	TimestampISO8601      = "ISO-8601"
	TimestampNone         = "None"
)

// roots are where a BulkData object hangs: TR-181 devices and TR-098 ones.
var roots = []string{"Device.", "InternetGatewayDevice."}

// Profile is one enabled Profile.{i}. row as it reads at one moment.
type Profile struct {
	// Path is the row, "Device.BulkData.Profile.1.".
	Path       string
	Protocol   string
	Interval   time.Duration
	TimeRef    time.Time
	Format     string
	Timestamp  string
	Parameters []Reference
	// Retain is NumberOfRetainedFailedReports: -1 is unlimited.
	Retain int
	// HTTP is where an HTTP profile posts, with its RequestURIParameters
	// already in the URL's query.
	HTTP HTTPTarget
}

// Reference is one Parameter.{i}. row: the path, partial path or search
// path to collect, and the name a single value is reported under.
type Reference struct {
	Name      string
	Reference string
}

// HTTPTarget is a profile's HTTP. object.
type HTTPTarget struct {
	URL      string
	Username string
	Password string
}

// ProfilePaths lists every Profile.{i}. row in the tree.
func ProfilePaths(tree *paramtree.Tree) []string {
	var out []string
	for _, root := range roots {
		out = append(out, tree.Instances(root+"BulkData.Profile.")...)
	}
	return out
}

// Read reads the Profile.{i}. row at inst. A nil profile with a nil error
// is one that is off; an error is one that is on but cannot be delivered as
// configured.
func Read(tree *paramtree.Tree, inst string) (*Profile, error) {
	get := func(leaf string) string {
		v, err := tree.Get(inst + leaf)
		if err != nil {
			return ""
		}
		return v.Raw
	}
	if e := get("Enable"); e != "true" && e != "1" {
		return nil, nil
	}
	p := &Profile{
		Path:      inst,
		Protocol:  get("Protocol"),
		Format:    get("JSONEncoding.ReportFormat"),
		Timestamp: get("JSONEncoding.ReportTimestamp"),
	}
	if e := get("EncodingType"); e != EncodingJSON {
		return nil, fmt.Errorf("EncodingType %q is not %s", e, EncodingJSON)
	}
	secs, err := strconv.Atoi(get("ReportingInterval"))
	if err != nil || secs < 1 {
		return nil, fmt.Errorf("ReportingInterval %q is not a positive number of seconds", get("ReportingInterval"))
	}
	p.Interval = time.Duration(secs) * time.Second
	if n, err := strconv.Atoi(get("NumberOfRetainedFailedReports")); err == nil {
		p.Retain = n
	}
	if ref := get("TimeReference"); ref != "" && !strings.HasPrefix(ref, "0001-01-01") {
		if t, err := time.Parse(time.RFC3339, ref); err == nil {
			p.TimeRef = t
		}
	}
	for _, row := range tree.Instances(inst + "Parameter.") {
		rel := strings.TrimPrefix(row, inst)
		if reference := get(rel + "Reference"); reference != "" {
			p.Parameters = append(p.Parameters, Reference{Name: get(rel + "Name"), Reference: reference})
		}
	}
	if p.Protocol == ProtocolHTTP {
		target, err := httpTarget(tree, inst, get)
		if err != nil {
			return nil, err
		}
		p.HTTP = target
	}
	return p, nil
}

// httpTarget reads HTTP.URL and adds HTTP.RequestURIParameter.{i}. to its
// query (TR-157 A.4.2.1): device values a collector learns the sender from,
// oui, pc and sn by convention.
func httpTarget(tree *paramtree.Tree, inst string, get func(string) string) (HTTPTarget, error) {
	u, err := url.Parse(get("HTTP.URL"))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return HTTPTarget{}, fmt.Errorf("HTTP.URL %q is not an absolute URL", get("HTTP.URL"))
	}
	q := u.Query()
	for _, row := range tree.Instances(inst + "HTTP.RequestURIParameter.") {
		rel := strings.TrimPrefix(row, inst)
		name, ref := get(rel+"Name"), get(rel+"Reference")
		if name == "" || ref == "" {
			continue
		}
		if v, err := tree.Get(ref); err == nil {
			q.Set(name, v.Raw)
		}
	}
	u.RawQuery = q.Encode()
	return HTTPTarget{URL: u.String(), Username: get("HTTP.Username"), Password: get("HTTP.Password")}, nil
}

// FirstDue is when a profile first reports. TR-157 A.2.2: with a
// TimeReference, reports fall on the boundaries the reference and the
// interval define; without one, one interval from now.
func FirstDue(now time.Time, p *Profile) time.Time {
	if p.TimeRef.IsZero() {
		return now.Add(p.Interval)
	}
	if now.Before(p.TimeRef) {
		return p.TimeRef
	}
	periods := now.Sub(p.TimeRef)/p.Interval + 1
	return p.TimeRef.Add(periods * p.Interval)
}
