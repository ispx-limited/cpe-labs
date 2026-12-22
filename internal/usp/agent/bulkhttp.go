package agent

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

// BulkDataProtocolHTTP is the Profile.{i}.Protocol of a profile whose
// reports are POSTed to a collector over HTTP, the transport a TR-069
// device uses (TR-157 Annex A.4).
const BulkDataProtocolHTTP = "HTTP"

// RunHTTPBulkData sends the reports of every enabled HTTP profile in the
// tree's BulkData object, under Device. or InternetGatewayDevice., until
// ctx ends. It runs beside a device whatever protocol manages it: an ACS
// creates the profile over TR-069, a controller over USP, or the profile
// ships with one already configured.
func RunHTTPBulkData(ctx context.Context, tree *paramtree.Tree, log *slog.Logger) {
	h := &httpBulkData{tree: tree, log: log, client: &http.Client{Timeout: 30 * time.Second}, due: map[string]time.Time{}}
	t := time.NewTicker(bulkDataTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			h.tick(ctx, now)
		}
	}
}

type httpBulkData struct {
	tree   *paramtree.Tree
	log    *slog.Logger
	client *http.Client
	due    map[string]time.Time
}

type httpBulkProfile struct {
	spec                *bulkDataSpec
	url, user, password string
}

func (h *httpBulkData) tick(ctx context.Context, now time.Time) {
	live := map[string]bool{}
	for _, root := range []string{"Device.", "InternetGatewayDevice."} {
		for _, inst := range childInstances(h.tree, root+"BulkData.Profile.") {
			p := readHTTPBulkProfile(h.tree, inst)
			if p == nil {
				continue
			}
			live[inst] = true
			due, ok := h.due[inst]
			if !ok {
				h.due[inst] = firstDue(now, p.spec)
				continue
			}
			if now.Before(due) {
				continue
			}
			for !due.After(now) {
				due = due.Add(p.spec.interval)
			}
			h.due[inst] = due
			h.post(ctx, inst, p, now)
		}
	}
	for inst := range h.due {
		if !live[inst] {
			delete(h.due, inst)
		}
	}
}

// readHTTPBulkProfile is an enabled JSON profile on the HTTP transport,
// or nil.
func readHTTPBulkProfile(tree *paramtree.Tree, inst string) *httpBulkProfile {
	get := func(leaf string) string {
		v, err := tree.Get(inst + leaf)
		if err != nil {
			return ""
		}
		return v.Raw
	}
	if e := get(bulkParamEnable); e != "true" && e != "1" {
		return nil
	}
	if get(bulkParamProtocol) != BulkDataProtocolHTTP || get(bulkParamEncoding) != BulkDataEncodingJSON || get("HTTP.URL") == "" {
		return nil
	}
	secs, err := strconv.Atoi(get(bulkParamInterval))
	if err != nil || secs < 1 {
		return nil
	}
	spec := &bulkDataSpec{interval: time.Duration(secs) * time.Second, format: get(bulkParamReportFmt), timestamp: get(bulkParamReportTS)}
	if ref := get(bulkParamTimeRef); ref != "" && !strings.HasPrefix(ref, "0001-01-01") {
		if t, err := time.Parse(time.RFC3339, ref); err == nil {
			spec.timeRef = t
		}
	}
	for _, row := range childInstances(tree, inst+bulkParamTable) {
		rel := strings.TrimPrefix(row, inst)
		if reference := get(rel + bulkParamRefRef); reference != "" {
			spec.parameters = append(spec.parameters, bulkDataReference{name: get(rel + bulkParamRefName), reference: reference})
		}
	}
	// HTTP.RequestURIParameter.{i}. names device values to add to the
	// URL's query (TR-157 A.4.2.1), how a collector learns who sent a
	// report: oui, pc and sn by convention.
	target := get("HTTP.URL")
	if u, err := url.Parse(target); err == nil {
		q := u.Query()
		for _, row := range childInstances(tree, inst+"HTTP.RequestURIParameter.") {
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
		target = u.String()
	}
	return &httpBulkProfile{spec: spec, url: target, user: get("HTTP.Username"), password: get("HTTP.Password")}
}

// post collects one report and sends it as TR-157 A.4.2 describes: a JSON
// body, the report format in a header, Basic authentication when the
// profile has a username. A report that fails is not kept: the next one
// carries current values.
func (h *httpBulkData) post(ctx context.Context, inst string, p *httpBulkProfile, now time.Time) {
	entry, n := collectReport(h.tree, p.spec, now, func(string) {})
	if h.send(ctx, inst, p, []map[string]any{entry}) {
		h.log.Info("bulkdata: report delivered", "profile", inst, "parameters", n)
	}
}

// send POSTs reports as one JSON document and says whether the collector
// took them.
func (h *httpBulkData) send(ctx context.Context, inst string, p *httpBulkProfile, reports []map[string]any) bool {
	body, err := encodeBulkDataReport(reports)
	if err != nil {
		h.log.Warn("bulkdata: report not encodable", "profile", inst, "err", err.Error())
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url, bytes.NewReader([]byte(body)))
	if err != nil {
		h.log.Warn("bulkdata: bad URL", "profile", inst, "err", err.Error())
		return false
	}
	format := p.spec.format
	if format == "" {
		format = bulkReportFormatNVP
	}
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	req.Header.Set("BBF-Report-Format", format)
	if p.user != "" {
		req.SetBasicAuth(p.user, p.password)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		h.log.Warn("bulkdata: report not delivered", "profile", inst, "err", err.Error())
		return false
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		h.log.Warn("bulkdata: report refused", "profile", inst, "status", fmt.Sprint(resp.StatusCode))
		return false
	}
	return true
}
