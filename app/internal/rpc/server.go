package rpc

import (
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"time"
)

// maxBodySize limits POST bodies accepted from the extension.
const maxBodySize = 32 << 10

// Server is the loopback HTTP endpoint the browser extension talks to.
// It answers CORS preflights so the content script can POST from the
// miruro.cx page origin.
type Server struct {
	status *Status
	client *Client
	log    *log.Logger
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
