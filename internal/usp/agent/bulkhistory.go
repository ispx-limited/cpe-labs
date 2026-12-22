package agent

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

// BulkHistory holds the reports a device's HTTP Bulk Data profiles would
// have sent over a span it did not run through for real, to deliver at
// once as retained reports, each with its own CollectionTime (TR-157 A.2.3).
type BulkHistory struct {
	tree    *paramtree.Tree
	next    map[string]time.Time
	reports map[string][]map[string]any
	profile map[string]*httpBulkProfile
}

// NewBulkHistory starts recording for tree.
func NewBulkHistory(tree *paramtree.Tree) *BulkHistory {
	return &BulkHistory{tree: tree, next: map[string]time.Time{}, reports: map[string][]map[string]any{}, profile: map[string]*httpBulkProfile{}}
}

// Collect records a report for every enabled HTTP profile that is due at t.
func (b *BulkHistory) Collect(t time.Time) {
	for _, root := range []string{"Device.", "InternetGatewayDevice."} {
		for _, inst := range childInstances(b.tree, root+"BulkData.Profile.") {
			p := readHTTPBulkProfile(b.tree, inst)
			if p == nil {
				continue
			}
			if next, ok := b.next[inst]; ok && t.Before(next) {
				continue
			}
			entry, _ := collectReport(b.tree, p.spec, t, func(string) {})
			b.reports[inst] = append(b.reports[inst], entry)
			b.profile[inst] = p
			b.next[inst] = t.Add(p.spec.interval)
		}
	}
}

// Send delivers what was recorded, oldest first, a batch of reports per
// POST so no request is too large for a collector to take.
func (b *BulkHistory) Send(ctx context.Context, log *slog.Logger) {
	h := &httpBulkData{tree: b.tree, log: log, client: &http.Client{Timeout: 60 * time.Second}}
	const batch = 30
	for inst, reports := range b.reports {
		sent := 0
		for i := 0; i < len(reports); i += batch {
			if h.send(ctx, inst, b.profile[inst], reports[i:min(i+batch, len(reports))]) {
				sent += min(batch, len(reports)-i)
			}
		}
		log.Info("bulkdata: history delivered", "profile", inst, "reports", sent, "of", len(reports))
	}
}
