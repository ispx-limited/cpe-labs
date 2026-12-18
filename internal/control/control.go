// Package control is the simulator's local control surface: an HTTP
// listener that stands in for what happens at a CPE away from its ACS.
//
// An ACS only ever sees a device through the management protocol, and
// some of what a real device does never crosses it: a subscriber
// changes a setting in the device's own GUI, a firewall in front of the
// device starts dropping connection requests, somebody power-cycles the
// box. A test of how an ACS copes with those needs a way to make them
// happen, and that way must not be the ACS.
//
// The listener is off unless an address is given, has no
// authentication, and is meant for a lab network or loopback only.
package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ispx-limited/cpe-labs/internal/cpeerr"
	"github.com/ispx-limited/cpe-labs/internal/cwmp/cr"
	"github.com/ispx-limited/cpe-labs/internal/paramtree"
)

// CPE is one simulated device as the control surface reaches it.
type CPE struct {
	ID     string
	Serial string
	Tree   *paramtree.Tree

	// SetReachability changes how the device's connection-request
	// endpoint treats requests. Nil when the device has no endpoint.
	SetReachability func(cr.Reachability) error

	// Inform opens a session with the ACS now, as the periodic timer
	// would. Nil when the device does not speak CWMP.
	Inform func(ctx context.Context) error

	// ConnectionRequests reports how many connection requests the
	// device has accepted and how many a completed session has
	// answered. Nil when the device does not speak CWMP.
	ConnectionRequests func() (accepted, answered uint64)
}

// Server serves the control API for a fleet.
type Server struct {
	mu   sync.RWMutex
	cpes map[string]*CPE // by ID and by serial

	srv  *http.Server
	addr net.Addr
}

// New returns a Server with no devices. Register adds them.
func New() *Server {
	return &Server{cpes: make(map[string]*CPE)}
}

// Register makes a device reachable by its ID and by its serial number.
func (s *Server) Register(c *CPE) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cpes[c.ID] = c
	if c.Serial != "" {
		s.cpes[c.Serial] = c
	}
}

// Start binds addr and serves in the background.
func (s *Server) Start(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("control: listen %s: %w", addr, err)
	}
	s.addr = ln.Addr()
	s.srv = &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = s.srv.Serve(ln) }()
	return nil
}

// Addr is the bound address, valid after Start.
func (s *Server) Addr() net.Addr { return s.addr }

// Shutdown stops the listener.
func (s *Server) Shutdown(ctx context.Context) error {
	if s.srv == nil {
		return nil
	}
	return s.srv.Shutdown(ctx)
}

// Handler is the API as an http.Handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /cpes", s.listCPEs)
	mux.HandleFunc("GET /cpes/{cpe}", s.getCPE)
	mux.HandleFunc("GET /cpes/{cpe}/parameters", s.getParameters)
	mux.HandleFunc("PATCH /cpes/{cpe}/parameters", s.setParameters)
	mux.HandleFunc("PUT /cpes/{cpe}/connection-request", s.setConnectionRequest)
	mux.HandleFunc("POST /cpes/{cpe}/inform", s.inform)
	return mux
}

type cpeSummary struct {
	ID     string `json:"id"`
	Serial string `json:"serial"`
}

func (s *Server) listCPEs(w http.ResponseWriter, _ *http.Request) {
	s.mu.RLock()
	seen := make(map[*CPE]struct{}, len(s.cpes))
	out := make([]cpeSummary, 0, len(s.cpes))
	for _, c := range s.cpes {
		if _, dup := seen[c]; dup {
			continue
		}
		seen[c] = struct{}{}
		out = append(out, cpeSummary{ID: c.ID, Serial: c.Serial})
	}
	s.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	writeJSON(w, http.StatusOK, map[string]any{"cpes": out})
}

func (s *Server) lookup(w http.ResponseWriter, r *http.Request) *CPE {
	s.mu.RLock()
	c := s.cpes[r.PathValue("cpe")]
	s.mu.RUnlock()
	if c == nil {
		writeError(w, http.StatusNotFound, "no such CPE; use its id or serial number from GET /cpes")
	}
	return c
}

// getCPE describes one device, with the state of its connection
// requests: an ACS learns that a request was accepted the moment the
// device answers it, and nothing tells it when the session that request
// started has ended. A test that wakes a device and then looks at what
// the session did needs to know exactly that, and it is the device that
// knows.
func (s *Server) getCPE(w http.ResponseWriter, r *http.Request) {
	c := s.lookup(w, r)
	if c == nil {
		return
	}
	out := map[string]any{"id": c.ID, "serial": c.Serial}
	if c.ConnectionRequests != nil {
		accepted, answered := c.ConnectionRequests()
		out["connection_requests"] = map[string]uint64{"accepted": accepted, "answered": answered}
	}
	writeJSON(w, http.StatusOK, out)
}

// getParameters answers ?path= for each path given. A path ending in a
// dot is read as a subtree, the way GetParameterValues reads a partial
// path.
func (s *Server) getParameters(w http.ResponseWriter, r *http.Request) {
	c := s.lookup(w, r)
	if c == nil {
		return
	}
	paths := r.URL.Query()["path"]
	if len(paths) == 0 {
		writeError(w, http.StatusBadRequest, "give at least one path query parameter")
		return
	}
	out := make(map[string]string)
	for _, p := range paths {
		if strings.HasSuffix(p, ".") {
			err := c.Tree.Walk(p, -1, func(path string, v paramtree.Value) error {
				out[path] = v.Raw
				return nil
			})
			if err != nil {
				writeTreeError(w, err)
				return
			}
			continue
		}
		v, err := c.Tree.Get(p)
		if err != nil {
			writeTreeError(w, err)
			return
		}
		out[p] = v.Raw
	}
	writeJSON(w, http.StatusOK, map[string]any{"parameters": out})
}

type setRequest struct {
	Parameters map[string]string `json:"parameters"`
}

// setParameters changes values the way the device itself would, as a
// subscriber's change in its GUI does. The write does not go through
// the ACS and is not checked against the leaf being writable to one. It
// honors the notification attributes the ACS has set, so a change to a
// parameter nobody watches is invisible to the ACS until it reads.
//
// Every value is validated before any is written.
func (s *Server) setParameters(w http.ResponseWriter, r *http.Request) {
	c := s.lookup(w, r)
	if c == nil {
		return
	}
	var req setRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "body must be JSON: {\"parameters\": {\"path\": \"value\"}}")
		return
	}
	if len(req.Parameters) == 0 {
		writeError(w, http.StatusBadRequest, "parameters is empty")
		return
	}
	paths := make([]string, 0, len(req.Parameters))
	for p := range req.Parameters {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		v, err := c.Tree.Get(p)
		if err != nil {
			writeTreeError(w, err)
			return
		}
		if err := paramtree.Validate(v.Type, req.Parameters[p]); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("%s: %v", p, err))
			return
		}
	}
	for _, p := range paths {
		if err := c.Tree.SetSystem(p, req.Parameters[p]); err != nil {
			writeTreeError(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

type connectionRequestMode struct {
	Mode string `json:"mode"`
}

func (s *Server) setConnectionRequest(w http.ResponseWriter, r *http.Request) {
	c := s.lookup(w, r)
	if c == nil {
		return
	}
	if c.SetReachability == nil {
		writeError(w, http.StatusConflict, "this CPE has no connection-request listener")
		return
	}
	var req connectionRequestMode
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "body must be JSON: {\"mode\": \"answer\"}")
		return
	}
	var mode cr.Reachability
	switch req.Mode {
	case "answer":
		mode = cr.Answer
	case "silent":
		mode = cr.Silent
	case "refuse":
		mode = cr.Refuse
	default:
		writeError(w, http.StatusBadRequest, "mode must be answer, silent or refuse")
		return
	}
	if err := c.SetReachability(mode); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) inform(w http.ResponseWriter, r *http.Request) {
	c := s.lookup(w, r)
	if c == nil {
		return
	}
	if c.Inform == nil {
		writeError(w, http.StatusConflict, "this CPE does not speak CWMP")
		return
	}
	if err := c.Inform(r.Context()); err != nil {
		writeError(w, http.StatusBadGateway, "session failed: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeTreeError(w http.ResponseWriter, err error) {
	var ce *cpeerr.Error
	if errors.As(err, &ce) && ce.Kind == cpeerr.KindNotFound {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeError(w, http.StatusBadRequest, err.Error())
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
