package monitor

import (
	"context"
	"fmt"
	"sync"
	"time"

	"ideacosmic-linux-srv-dashboard/internal/alert"
	"ideacosmic-linux-srv-dashboard/internal/metrics"
)

const (
	maxHistoryPoints = 60
	maxEvents        = 50
)

// Monitor continuously polls a Collector, tracks state transitions,
// keeps recent history in memory, and broadcasts live snapshots to SSE clients.
type Monitor struct {
	collector metrics.Collector
	notifier  alert.Notifier
	interval  time.Duration

	mu          sync.RWMutex
	initialized bool
	latest      metrics.Snapshot
	history     []metrics.HistoryPoint
	events      []metrics.Event
	subscribers map[chan metrics.Snapshot]struct{}
}

func New(collector metrics.Collector, notifier alert.Notifier, interval time.Duration) *Monitor {
	if notifier == nil {
		notifier = alert.NoopNotifier{}
	}
	if interval <= 0 {
		interval = 2 * time.Second
	}
	m := &Monitor{
		collector:   collector,
		notifier:    notifier,
		interval:    interval,
		history:     make([]metrics.HistoryPoint, 0, maxHistoryPoints),
		events:      make([]metrics.Event, 0, maxEvents),
		subscribers: make(map[chan metrics.Snapshot]struct{}),
	}
	// Collect one initial snapshot synchronously so /api/status is never empty on boot.
	m.PollOnce(context.Background())
	return m
}

// Run polls metrics until ctx is cancelled.
func (m *Monitor) Run(ctx context.Context) {
	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.PollOnce(ctx)
		}
	}
}

// PollOnce collects a snapshot, checks power/lid transitions, updates history, and notifies subscribers.
func (m *Monitor) PollOnce(ctx context.Context) metrics.Snapshot {
	snap := m.collector.Collect()

	var toNotify []metrics.Event

	m.mu.Lock()
	if !m.initialized {
		m.initialized = true
		statusText := "AC Power Online"
		sev := "info"
		if !snap.Power.ACOnline {
			statusText = "STARTED ON BATTERY (AC UNPLUGGED)"
			sev = "critical"
		}
		m.appendEventLocked(metrics.Event{
			Timestamp: snap.Timestamp,
			Type:      "MONITOR_STARTED",
			Severity:  sev,
			Message:   fmt.Sprintf("Monitor started — %s (Battery %d%%)", statusText, snap.Power.BatteryPercent),
		})
	} else {
		// Detect AC power loss or restoration (primary goal of this dashboard).
		if m.latest.Power.ACOnline && !snap.Power.ACOnline {
			ev := metrics.Event{
				Timestamp: snap.Timestamp,
				Type:      "AC_UNPLUGGED",
				Severity:  "critical",
				Message:   fmt.Sprintf("AC power LOST! Server switched to battery (%d%%)", snap.Power.BatteryPercent),
			}
			m.appendEventLocked(ev)
			toNotify = append(toNotify, ev)
		} else if !m.latest.Power.ACOnline && snap.Power.ACOnline {
			ev := metrics.Event{
				Timestamp: snap.Timestamp,
				Type:      "AC_RESTORED",
				Severity:  "info",
				Message:   fmt.Sprintf("AC power RESTORED (Battery %d%%)", snap.Power.BatteryPercent),
			}
			m.appendEventLocked(ev)
			toNotify = append(toNotify, ev)
		}

		// Detect lid open/close changes.
		if m.latest.LidState != "" && snap.LidState != "" && m.latest.LidState != snap.LidState {
			sev := "info"
			if snap.LidState == "open" {
				sev = "warn"
			}
			ev := metrics.Event{
				Timestamp: snap.Timestamp,
				Type:      "LID_CHANGED",
				Severity:  sev,
				Message:   fmt.Sprintf("Laptop lid state changed: %s -> %s", m.latest.LidState, snap.LidState),
			}
			m.appendEventLocked(ev)
			toNotify = append(toNotify, ev)
		}
	}

	m.latest = snap
	m.history = append(m.history, metrics.HistoryPoint{
		Timestamp:  snap.Timestamp,
		ACOnline:   snap.Power.ACOnline,
		BatteryPct: snap.Power.BatteryPercent,
		CPUPct:     snap.CPU.UsagePercent,
		MemPct:     snap.Memory.UsedPercent,
		CPUTempC:   snap.Temps.CPUC,
	})
	if len(m.history) > maxHistoryPoints {
		m.history = m.history[len(m.history)-maxHistoryPoints:]
	}

	// Fan-out to SSE subscribers without ever blocking the poller.
	for ch := range m.subscribers {
		select {
		case ch <- snap:
		default:
		}
	}
	m.mu.Unlock()

	for _, ev := range toNotify {
		m.notifier.Notify(ctx, ev, snap)
	}
	return snap
}

func (m *Monitor) appendEventLocked(ev metrics.Event) {
	// Keep newest events first.
	m.events = append([]metrics.Event{ev}, m.events...)
	if len(m.events) > maxEvents {
		m.events = m.events[:maxEvents]
	}
}

func (m *Monitor) Latest() metrics.Snapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.latest
}

func (m *Monitor) History() ([]metrics.HistoryPoint, []metrics.Event) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	pts := make([]metrics.HistoryPoint, len(m.history))
	copy(pts, m.history)
	evs := make([]metrics.Event, len(m.events))
	copy(evs, m.events)
	return pts, evs
}

// Subscribe registers a channel that receives every new Snapshot.
// Always call the returned unsubscribe func when the client disconnects.
func (m *Monitor) Subscribe() (<-chan metrics.Snapshot, func()) {
	ch := make(chan metrics.Snapshot, 4)
	m.mu.Lock()
	m.subscribers[ch] = struct{}{}
	m.mu.Unlock()

	unsub := func() {
		m.mu.Lock()
		if _, ok := m.subscribers[ch]; ok {
			delete(m.subscribers, ch)
			close(ch)
		}
		m.mu.Unlock()
	}
	return ch, unsub
}
