package bulkdata

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

// Sender delivers one encoded report document for a profile. An error
// means the collector did not take it, and the reports in it are retained.
type Sender func(ctx context.Context, p *Profile, document []byte) error

// tick is how often the scheduler looks for a due report. A second bounds
// the lateness of a report at a second, and the look is a handful of tree
// reads per profile, so a thousand devices in one process spend nothing
// measurable on it.
const tick = time.Second

// maxRetained bounds NumberOfRetainedFailedReports=-1, which the data model
// defines as unlimited. A device cut off from its collector for a day would
// otherwise grow without limit; a real one has a small fixed buffer.
const maxRetained = 100

// Scheduler sends the reports of one device's profiles, each through the
// Sender registered for its Protocol.
type Scheduler struct {
	tree *paramtree.Tree
	log  *slog.Logger

	mu       sync.Mutex
	senders  map[string]Sender
	profiles map[string]*state
}

// state is what the scheduler remembers about a profile between ticks.
type state struct {
	interval time.Duration
	nextDue  time.Time
	retained []Report
	// skipped marks a profile already logged as one that cannot be
	// delivered, so it is reported once and not every second.
	skipped bool
}

// NewScheduler returns a scheduler for tree with no senders.
func NewScheduler(tree *paramtree.Tree, log *slog.Logger) *Scheduler {
	return &Scheduler{tree: tree, log: log, senders: map[string]Sender{}, profiles: map[string]*state{}}
}

// Handle registers the sender for profiles whose Protocol is protocol.
func (s *Scheduler) Handle(protocol string, send Sender) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.senders[protocol] = send
}

// sender is the sender registered for protocol, or nil.
func (s *Scheduler) sender(protocol string) Sender {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.senders[protocol]
}

// Run ticks until ctx ends.
func (s *Scheduler) Run(ctx context.Context) {
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			s.Tick(ctx, now)
		}
	}
}

// Tick reads the profile table and sends every report that is due at now.
//
// The table is read again on every tick rather than cached, because the ACS
// or controller can rewrite it at any moment: a profile disabled a second
// ago must not send, and one whose interval just changed moves to the new
// cadence.
func (s *Scheduler) Tick(ctx context.Context, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	live := map[string]bool{}
	for _, inst := range ProfilePaths(s.tree) {
		p, err := Read(s.tree, inst)
		if p == nil && err == nil {
			continue
		}
		live[inst] = true
		var send Sender
		if err == nil {
			if send = s.senders[p.Protocol]; send == nil {
				err = fmt.Errorf("no transport for Protocol %q on this device", p.Protocol)
			}
		}
		st := s.profiles[inst]
		if err != nil {
			if st == nil || !st.skipped {
				s.log.Warn("bulkdata: profile not delivered", "profile", inst, "reason", err.Error())
				s.profiles[inst] = &state{skipped: true}
			}
			continue
		}
		if st == nil || st.skipped || st.interval != p.Interval {
			// New, or the cadence changed: the first report is one interval
			// out, or on the next TimeReference boundary.
			next := &state{interval: p.Interval, nextDue: FirstDue(now, p)}
			if st != nil {
				next.retained = st.retained
			}
			st = next
			s.profiles[inst] = st
		}
		if now.Before(st.nextDue) {
			continue
		}
		s.send(ctx, p, st, send, now)
		// Step past the present rather than to the slot after the one that
		// fired, so a stalled process does not burst a backlog of reports
		// the moment it resumes.
		for !st.nextDue.After(now) {
			st.nextDue = st.nextDue.Add(p.Interval)
		}
	}
	for inst := range s.profiles {
		if !live[inst] {
			delete(s.profiles, inst)
		}
	}
}

// send collects one report and sends it after whatever earlier reports are
// still waiting.
func (s *Scheduler) send(ctx context.Context, p *Profile, st *state, send Sender, now time.Time) {
	entry, missing := Collect(s.tree, p, now)
	for _, ref := range missing {
		s.log.Debug("bulkdata: reference not in tree, omitted", "profile", p.Path, "reference", ref)
	}
	reports := append(append([]Report{}, st.retained...), entry)
	doc, err := Encode(reports)
	if err != nil {
		s.log.Warn("bulkdata: report not encodable", "profile", p.Path, "err", err.Error())
		return
	}
	err = send(ctx, p, doc)
	if err == nil {
		s.log.Info("bulkdata: report delivered", "profile", p.Path, "protocol", p.Protocol,
			"parameters", len(p.Parameters)-len(missing), "retained", len(st.retained))
		st.retained = nil
		return
	}
	if p.Retain == 0 {
		s.log.Warn("bulkdata: report lost", "profile", p.Path, "reason", err.Error())
		return
	}
	// TR-157 A.2.3: a failed report is retained and sent with the next one,
	// up to NumberOfRetainedFailedReports.
	st.retained = append(st.retained, entry)
	limit := p.Retain
	if limit < 0 || limit > maxRetained {
		limit = maxRetained
	}
	lost := 0
	if len(st.retained) > limit {
		lost = len(st.retained) - limit
		st.retained = st.retained[lost:]
	}
	s.log.Warn("bulkdata: report retained", "profile", p.Path, "reason", err.Error(),
		"retained", len(st.retained), "lost", lost)
}
