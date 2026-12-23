package monitor

import (
	"context"
	"testing"
	"time"

	"ideacosmic-linux-srv-dashboard/internal/metrics"
)

type spyNotifier struct {
	events []metrics.Event
}

func (s *spyNotifier) Notify(_ context.Context, ev metrics.Event, _ metrics.Snapshot) {
	s.events = append(s.events, ev)
}

func TestMonitor_DetectsACUnplugAndRestore(t *testing.T) {
	mock := metrics.NewMockCollector()
	spy := &spyNotifier{}
	mon := New(mock, spy, time.Second)

	if !mon.Latest().Power.ACOnline {
		t.Fatalf("expected initial ACOnline=true")
	}

	// Unplug AC
	mock.ToggleAC()
	mon.PollOnce(context.Background())

	if len(spy.events) != 1 || spy.events[0].Type != "AC_UNPLUGGED" || spy.events[0].Severity != "critical" {
		t.Fatalf("expected critical AC_UNPLUGGED alert, got %+v", spy.events)
	}

	// Plug AC back in
	mock.ToggleAC()
	mon.PollOnce(context.Background())

	if len(spy.events) != 2 || spy.events[1].Type != "AC_RESTORED" {
		t.Fatalf("expected AC_RESTORED alert, got %+v", spy.events)
	}

	pts, evs := mon.History()
	if len(pts) != 3 {
		t.Errorf("history points = %d, want 3", len(pts))
	}
	if len(evs) != 3 {
		t.Errorf("events = %d, want 3 (start + unplug + restore)", len(evs))
	}
}
