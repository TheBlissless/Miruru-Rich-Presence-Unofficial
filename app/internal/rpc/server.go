package rpc

import (
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"sync"
	"time"
)

const (
	// maxBodySize limits POST bodies accepted from the extension.
	maxBodySize = 32 << 10

	// activityTTL is how long the presence survives after the last POST
	// from the extension. The content script re-sends its payload every
	// ~2s (worst case 20s; once a minute when Chrome throttles hidden
	// tabs), so any live miruro tab keeps the heartbeat fresh. When the
	// browser quits, the extension's beforeunload clear is routinely
	// lost — the MV3 service worker is torn down mid-relay and the
	// sendBeacon fallback is blocked by Chrome's Local Network Access
	// policy — and without a watchdog the last activity would stick on
	// Discord forever (it is even re-applied after Discord reconnects).
	activityTTL = 2 * time.Minute

	// watchdogTick is how often the heartbeat is checked.
	watchdogTick = 15 * time.Second
)

// Server is the loopback HTTP endpoint the browser extension talks to.
// It answers CORS preflights so the content script can POST from the
// miruro.cx page origin.
type Server struct {
	status *Status
	client *Client
	log    *log.Logger

	mu          sync.Mutex
	lastSeen    time.Time // when the last /activity POST arrived
	sawActivity bool      // whether any POST has arrived since start
}

// StartServer starts the loopback HTTP server and blocks serving requests.
func StartServer(addr string, status *Status, client *Client, logger *log.Logger) error {
	if logger == nil {
		logger = log.Default()
	}
	s := &Server{status: status, client: client, log: logger}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err // "listening on" is only logged after the bind really worked
	}
	logger.Printf("http: listening on http://%s", addr)
	go s.watchdog() // clears the presence when the extension stops POSTing
	srv := &http.Server{Handler: s.mux()}
	return srv.Serve(ln)
}

func (s *Server) mux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/activity", s.handleActivity)
	mux.HandleFunc("/health", s.handleHealth)
	return s.withCORS(mux)
}

// withCORS allows the miruro page origin to POST (content-script fetches are
// subject to the page's CORS rules; the preflight also carries the
// Private-Network-Access header on newer Chrome versions).
func (s *Server) withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		h.Set("Access-Control-Allow-Headers", "Content-Type")
		h.Set("Access-Control-Allow-Private-Network", "true")
		h.Set("Access-Control-Max-Age", "86400")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleActivity(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodySize))
	if err != nil {
		http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
		return
	}
	var a Activity
	if err := json.Unmarshal(body, &a); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}

	s.log.Printf("http: activity clear=%v details=%q state=%q", a.Clear, a.Details, a.State)
	if a.StartTimestamp != 0 || a.EndTimestamp != 0 {
		// Watching payload: prove the media times really left the extension
		// (elapsed/remaining derive directly from these against "now").
		s.log.Printf("http: media times start=%d end=%d now=%d (left=%ds)",
			a.StartTimestamp, a.EndTimestamp, time.Now().UnixMilli(),
			(a.EndTimestamp-time.Now().UnixMilli())/1000)
	}
	s.touch(time.Now())
	s.status.SetLast(&a)
	if !s.status.Enabled() {
		s.log.Printf("http: presence is disabled — activity ignored")
		writeJSON(w, map[string]any{"ok": true, "enabled": false})
		return
	}
	if a.Clear {
		s.client.Clear()
	} else {
		s.client.SetActivity(&a)
	}
	writeJSON(w, map[string]any{"ok": true, "enabled": true})
}

// touch records a heartbeat from the extension.
func (s *Server) touch(at time.Time) {
	s.mu.Lock()
	s.lastSeen = at
	s.sawActivity = true
	s.mu.Unlock()
}

// heartbeatAge returns how long ago the last /activity POST arrived, and
// whether one ever arrived.
func (s *Server) heartbeatAge(now time.Time) (time.Duration, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.sawActivity {
		return 0, false
	}
	return now.Sub(s.lastSeen), true
}

// checkStale clears the presence when the last heartbeat is older than
// activityTTL. A POST racing the check simply re-sends its payload within
// RESEND_MS (20s), so the tiny check-then-clear window self-heals.
func (s *Server) checkStale(now time.Time) {
	age, saw := s.heartbeatAge(now)
	if !saw || age <= activityTTL {
		return
	}
	if !s.client.HasActivity() {
		return
	}
	s.log.Printf("http: no extension heartbeat for %s — clearing presence (browser closed?)",
		age.Round(time.Second))
	s.client.Clear()
}

// watchdog periodically clears the presence when the extension stops
// heartbeating (browser quit, crashed or discarded tab, dead extension).
func (s *Server) watchdog() {
	t := time.NewTicker(watchdogTick)
	defer t.Stop()
	for range t.C {
		s.checkStale(time.Now())
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"ok":      true,
		"enabled": s.status.Enabled(),
		"discord": s.status.DiscordUp(),
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
