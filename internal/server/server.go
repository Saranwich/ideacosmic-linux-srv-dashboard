package server

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"time"

	"ideacosmic-linux-srv-dashboard/internal/metrics"
	"ideacosmic-linux-srv-dashboard/internal/monitor"
)

//go:embed web/*
var webAssets embed.FS

// Server wires HTTP routes (JSON API, SSE stream, embedded dashboard UI).
type Server struct {
	mon  *monitor.Monitor
	mock *metrics.MockCollector // nil in real Linux mode
	mux  *http.ServeMux
}

func New(mon *monitor.Monitor, mock *metrics.MockCollector) http.Handler {
	s := &Server{
		mon:  mon,
		mock: mock,
		mux:  http.NewServeMux(),
	}
	s.routes()
	return loggingMiddleware(s.mux)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.HandleFunc("GET /api/status", s.handleStatus)
	s.mux.HandleFunc("GET /api/history", s.handleHistory)
	s.mux.HandleFunc("GET /api/events", s.handleSSE)

	// Dev-only controls for testing power loss & lid transitions on macOS.
	if s.mock != nil {
		s.mux.HandleFunc("POST /api/mock/toggle-ac", s.handleMockToggleAC)
		s.mux.HandleFunc("POST /api/mock/toggle-lid", s.handleMockToggleLid)
	}

	sub, err := fs.Sub(webAssets, "web")
	if err != nil {
		log.Fatalf("embed web assets: %v", err)
	}
	s.mux.Handle("GET /", http.FileServer(http.FS(sub)))
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintln(w, "ok")
}

func (s *Server) handleStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.mon.Latest())
}

func (s *Server) handleHistory(w http.ResponseWriter, _ *http.Request) {
	pts, evs := s.mon.History()
	writeJSON(w, http.StatusOK, map[string]any{
		"points": pts,
		"events": evs,
	})
}

func (s *Server) handleMockToggleAC(w http.ResponseWriter, r *http.Request) {
	ac := s.mock.ToggleAC()
	snap := s.mon.PollOnce(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"ac_online": ac,
		"snapshot":  snap,
	})
}

func (s *Server) handleMockToggleLid(w http.ResponseWriter, r *http.Request) {
	lid := s.mock.ToggleLid()
	snap := s.mon.PollOnce(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"lid_state": lid,
		"snapshot":  snap,
	})
}

// handleSSE streams live Snapshot JSON payloads over Server-Sent Events.
func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	// Disable write deadline for this long-lived SSE stream.
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, unsub := s.mon.Subscribe()
	defer unsub()

	send := func(snap metrics.Snapshot) bool {
		b, err := json.Marshal(snap)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	// Push the latest snapshot immediately on connect.
	if !send(s.mon.Latest()) {
		return
	}

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case snap, open := <-ch:
			if !open || !send(snap) {
				return
			}
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("writeJSON error: %v", err)
	}
}

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		// Avoid cluttering logs on frequent SSE reconnects only if needed, keep clean one-liner.
		log.Printf("%s %s (%s) %v", r.Method, r.URL.Path, r.RemoteAddr, time.Since(start).Round(time.Millisecond))
	})
}
