package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ideacosmic-linux-srv-dashboard/internal/metrics"
	"ideacosmic-linux-srv-dashboard/internal/monitor"
)

func TestServer_Endpoints(t *testing.T) {
	mock := metrics.NewMockCollector()
	mon := monitor.New(mock, nil, time.Second)
	h := New(mon, mock)

	// 1. GET /health
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "ok" {
		t.Fatalf("/health = %d %q, want 200 ok", rec.Code, rec.Body.String())
	}

	// 2. GET /api/status
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var snap metrics.Snapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("unmarshal /api/status: %v", err)
	}
	if !snap.Power.ACOnline {
		t.Errorf("initial ACOnline = false, want true")
	}

	// 3. POST /api/mock/toggle-ac flips power state
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/mock/toggle-ac", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/mock/toggle-ac = %d, want 200", rec.Code)
	}
	if mon.Latest().Power.ACOnline {
		t.Errorf("expected ACOnline=false after toggle")
	}

	// 4. GET / serves embedded HTML dashboard
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "AC POWER ONLINE") {
		t.Fatalf("GET / failed: code=%d", rec.Code)
	}
}
