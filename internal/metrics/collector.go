package metrics

import (
	"math"
	"sync"
	"time"
)

// Collector gathers a fresh Snapshot of host metrics.
// Separating this behind an interface lets us read real /sys + /proc on Linux
// while developing and testing smoothly on macOS with MockCollector.
type Collector interface {
	Collect() Snapshot
}

// MockCollector simulates ideacosmic-srv metrics for local development on macOS.
type MockCollector struct {
	mu        sync.Mutex
	startedAt time.Time
	acOnline  bool
	battery   int
	lidClosed bool
	tick      int
}

func NewMockCollector() *MockCollector {
	return &MockCollector{
		startedAt: time.Now().Add(-3*time.Hour - 42*time.Minute),
		acOnline:  true,
		battery:   60,
		lidClosed: true,
	}
}

// ToggleAC flips simulated AC power state and returns the new value.
func (m *MockCollector) ToggleAC() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.acOnline = !m.acOnline
	return m.acOnline
}

// ToggleLid flips simulated lid state and returns the new state string.
func (m *MockCollector) ToggleLid() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lidClosed = !m.lidClosed
	if m.lidClosed {
		return "closed"
	}
	return "open"
}

func (m *MockCollector) Collect() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tick++

	// Gently drift battery down while unplugged, charge back up to 60% limit when plugged in.
	if !m.acOnline && m.tick%3 == 0 && m.battery > 5 {
		m.battery--
	} else if m.acOnline && m.tick%2 == 0 && m.battery < 60 {
		m.battery++
	}

	batteryStatus := "Not charging"
	if !m.acOnline {
		batteryStatus = "Discharging"
	} else if m.battery < 60 {
		batteryStatus = "Charging"
	}

	lid := "closed"
	if !m.lidClosed {
		lid = "open"
	}

	wave := math.Sin(float64(m.tick) * 0.45)
	cpuUsage := round1(18.5 + wave*7.5)
	cpuTemp := round1(47.2 + wave*3.2)
	gpuTemp := round1(40.5 + wave*1.8)
	nvmeTemp := round1(38.0 + wave*0.9)

	const gib = 1024 * 1024 * 1024
	totalMem := uint64(15 * gib)
	usedMem := uint64((4.2 + wave*0.25) * gib)
	availMem := totalMem - usedMem

	totalDisk := uint64(4769 * gib / 10)
	usedDisk := uint64(684 * gib / 10)

	return Snapshot{
		Timestamp: time.Now(),
		Hostname:  "ideacosmic-srv (mock)",
		MockMode:  true,
		UptimeSec: time.Since(m.startedAt).Seconds(),
		Power: PowerStats{
			ACOnline:           m.acOnline,
			BatteryPercent:     m.battery,
			BatteryStatus:      batteryStatus,
			ChargeEndThreshold: 60,
		},
		LidState: lid,
		CPU: CPUStats{
			UsagePercent: cpuUsage,
			Load1:        round2(0.42 + wave*0.12),
			Load5:        0.38,
			Load15:       0.31,
		},
		Memory: MemoryStats{
			TotalBytes:     totalMem,
			UsedBytes:      usedMem,
			AvailableBytes: availMem,
			UsedPercent:    round1(float64(usedMem) / float64(totalMem) * 100),
		},
		Disk: DiskStats{
			MountPath:   "/",
			TotalBytes:  totalDisk,
			UsedBytes:   usedDisk,
			FreeBytes:   totalDisk - usedDisk,
			UsedPercent: round1(float64(usedDisk) / float64(totalDisk) * 100),
		},
		Temps: TempStats{
			CPUC:  &cpuTemp,
			GPUC:  &gpuTemp,
			NVMeC: &nvmeTemp,
		},
	}
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
