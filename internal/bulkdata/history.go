package bulkdata

import (
	"context"
	"log/slog"
	"time"

	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

// History holds the reports a device's profiles would have sent over a
// span it did not run through for real, to deliver at once as retained
// reports, each with its own CollectionTime (TR-157 A.2.3).
type History struct {
	tree    *paramtree.Tree
	next    map[string]time.Time
	reports map[string][]Report
	profile map[string]*Profile
}

// NewHistory starts recording for tree.
func NewHistory(tree *paramtree.Tree) *History {
	return &History{tree: tree, next: map[string]time.Time{}, reports: map[string][]Report{}, profile: map[string]*Profile{}}
}

// Collect records a report for every enabled profile that is due at t.
func (h *History) Collect(t time.Time) {
	for _, inst := range ProfilePaths(h.tree) {
		p, err := Read(h.tree, inst)
		if p == nil || err != nil {
			continue
		}
		if next, ok := h.next[inst]; ok && t.Before(next) {
			continue
		}
		entry, _ := Collect(h.tree, p, t)
		h.reports[inst] = append(h.reports[inst], entry)
		h.profile[inst] = p
		h.next[inst] = t.Add(p.Interval)
	}
}

// historySenders is how many devices deliver their history at once: a fleet
// started together would otherwise send a day each to one collector in the
// same minute.
var historySenders = make(chan struct{}, 4)

// historyBatch is how many reports go in one document, so no request is too
// large for a collector to take.
const historyBatch = 30

// Send delivers what was recorded through the scheduler's senders, oldest
// first, a batch of reports at a time. A batch the collector does not take
// is kept and sent again, as TR-157 A.2.3 has a device retain a failed
// report, until ctx ends. A profile whose Protocol has no sender is
// dropped.
func (h *History) Send(ctx context.Context, s *Scheduler, log *slog.Logger) {
	select {
	case historySenders <- struct{}{}:
		defer func() { <-historySenders }()
	case <-ctx.Done():
		return
	}
	for inst, reports := range h.reports {
		p := h.profile[inst]
		send := s.sender(p.Protocol)
		if send == nil {
			log.Warn("bulkdata: history not delivered", "profile", inst, "reason", "no transport for Protocol "+p.Protocol+" on this device")
			continue
		}
		for i := 0; i < len(reports); i += historyBatch {
			doc, err := Encode(reports[i:min(i+historyBatch, len(reports))])
			if err != nil {
				log.Warn("bulkdata: history not encodable", "profile", inst, "err", err.Error())
				return
			}
			for wait := time.Second; ; wait = min(2*wait, time.Minute) {
				err := send(ctx, p, doc)
				if err == nil {
					break
				}
				log.Debug("bulkdata: history batch not taken, retrying", "profile", inst, "reason", err.Error())
				select {
				case <-ctx.Done():
					return
				case <-time.After(wait):
				}
			}
		}
		log.Info("bulkdata: history delivered", "profile", inst, "reports", len(reports))
	}
}
