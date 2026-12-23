package metrics

import "time"

// Snapshot holds one complete point-in-time reading of the server.
type Snapshot struct {
	Timestamp time.Time    `json:"timestamp"`
	Hostname  string       `json:"hostname"`
	MockMode  bool         `json:"mock_mode"`
	UptimeSec float64      `json:"uptime_sec"`
	Power     PowerStats   `json:"power"`
	LidState  string       `json:"lid_state"`
	CPU       CPUStats     `json:"cpu"`
	Memory    MemoryStats  `json:"memory"`
	Disk      DiskStats    `json:"disk"`
	Temps     TempStats    `json:"temps"`
	Warnings  []string     `json:"warnings,omitempty"`
}

// PowerStats captures AC adapter truth and battery telemetry.
// Always trust ACOnline (/sys/class/power_supply/AC0/online), NOT BatteryStatus alone,
// because ASUS charge_control_end_threshold (60%) reports "Not charging" while plugged in.
type PowerStats struct {
	ACOnline             bool   `json:"ac_online"`
	BatteryPercent       int    `json:"battery_percent"`
	BatteryStatus        string `json:"battery_status"`
	ChargeEndThreshold   int    `json:"charge_end_threshold,omitempty"`
}

// CPUStats holds aggregate CPU utilization and kernel load averages.
type CPUStats struct {
	UsagePercent float64 `json:"usage_percent"`
	Load1        float64 `json:"load_1"`
	Load5        float64 `json:"load_5"`
	Load15       float64 `json:"load_15"`
}

// MemoryStats holds host RAM utilization in bytes and percentage.
type MemoryStats struct {
	TotalBytes     uint64  `json:"total_bytes"`
	UsedBytes      uint64  `json:"used_bytes"`
	AvailableBytes uint64  `json:"available_bytes"`
	UsedPercent    float64 `json:"used_percent"`
}

// DiskStats holds root filesystem capacity in bytes and percentage.
type DiskStats struct {
	MountPath   string  `json:"mount_path"`
	TotalBytes  uint64  `json:"total_bytes"`
	UsedBytes   uint64  `json:"used_bytes"`
	FreeBytes   uint64  `json:"free_bytes"`
	UsedPercent float64 `json:"used_percent"`
}

// TempStats holds temperatures in degrees Celsius (nil when sensor is unavailable).
type TempStats struct {
	CPUC  *float64 `json:"cpu_c"`
	GPUC  *float64 `json:"gpu_c"`
	NVMeC *float64 `json:"nvme_c"`
}

// HistoryPoint is a compact sample kept in memory for live charts.
type HistoryPoint struct {
	Timestamp   time.Time `json:"timestamp"`
	ACOnline    bool      `json:"ac_online"`
	BatteryPct  int       `json:"battery_percent"`
	CPUPct      float64   `json:"cpu_percent"`
	MemPct      float64   `json:"mem_percent"`
	CPUTempC    *float64  `json:"cpu_temp_c"`
}

// Event records notable state changes (power loss, power restore, lid open/close).
type Event struct {
	Timestamp time.Time `json:"timestamp"`
	Type      string    `json:"type"`
	Severity  string    `json:"severity"` // "info", "warn", "critical"
	Message   string    `json:"message"`
}
