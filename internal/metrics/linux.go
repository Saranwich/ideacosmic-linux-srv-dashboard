package metrics

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// LinuxConfig holds mount points for host virtual filesystems inside Docker.
type LinuxConfig struct {
	SysPath  string // e.g. /host/sys (or /sys when running directly on host)
	ProcPath string // e.g. /host/proc (or /proc)
	RootPath string // e.g. /host/root (or /)
}

// LinuxCollector reads verified sysfs/procfs paths for ideacosmic-srv.
type LinuxCollector struct {
	cfg LinuxConfig

	mu          sync.Mutex
	prevTotal   uint64
	prevIdle    uint64
	hasPrevTick bool
}

func NewLinuxCollector(cfg LinuxConfig) *LinuxCollector {
	return &LinuxCollector{cfg: cfg}
}

func (c *LinuxCollector) Collect() Snapshot {
	snap := Snapshot{
		Timestamp: time.Now(),
		Hostname:  c.readHostname(),
		MockMode:  false,
	}

	var warnings []string

	power, err := c.readPower()
	if err != nil {
		warnings = append(warnings, err.Error())
	}
	snap.Power = power

	lid, err := c.readLidState()
	if err != nil {
		warnings = append(warnings, err.Error())
		snap.LidState = "unknown"
	} else {
		snap.LidState = lid
	}

	uptime, err := c.readUptime()
	if err != nil {
		warnings = append(warnings, err.Error())
	}
	snap.UptimeSec = uptime

	cpuStats, err := c.readCPU()
	if err != nil {
		warnings = append(warnings, err.Error())
	}
	snap.CPU = cpuStats

	memStats, err := c.readMemInfo()
	if err != nil {
		warnings = append(warnings, err.Error())
	}
	snap.Memory = memStats

	diskStats, err := readDiskStats(c.cfg.RootPath)
	if err != nil {
		warnings = append(warnings, err.Error())
	}
	snap.Disk = diskStats

	temps, err := c.readTemps()
	if err != nil {
		warnings = append(warnings, err.Error())
	}
	snap.Temps = temps

	snap.Warnings = warnings
	return snap
}

func (c *LinuxCollector) readHostname() string {
	// Reading host /proc/sys/kernel/hostname gives "ideacosmic-srv" even inside Docker.
	if s, err := readTrimmed(filepath.Join(c.cfg.ProcPath, "sys/kernel/hostname")); err == nil && s != "" {
		return s
	}
	if h, err := os.Hostname(); err == nil {
		return h
	}
	return "unknown"
}

func (c *LinuxCollector) readPower() (PowerStats, error) {
	var ps PowerStats
	var errs []string

	// AC0/online is the source of truth (1 = plugged in, 0 = unplugged).
	acRaw, err := readTrimmed(filepath.Join(c.cfg.SysPath, "class/power_supply/AC0/online"))
	if err != nil {
		errs = append(errs, "ac_online: "+err.Error())
	} else {
		ps.ACOnline = acRaw == "1"
	}

	batCapRaw, err := readTrimmed(filepath.Join(c.cfg.SysPath, "class/power_supply/BAT0/capacity"))
	if err != nil {
		errs = append(errs, "bat_capacity: "+err.Error())
	} else if v, parseErr := strconv.Atoi(batCapRaw); parseErr == nil {
		ps.BatteryPercent = v
	}

	batStatus, err := readTrimmed(filepath.Join(c.cfg.SysPath, "class/power_supply/BAT0/status"))
	if err != nil {
		errs = append(errs, "bat_status: "+err.Error())
		ps.BatteryStatus = "Unknown"
	} else {
		ps.BatteryStatus = batStatus
	}

	// Optional ASUS charge limit file (e.g. 60).
	if threshRaw, err := readTrimmed(filepath.Join(c.cfg.SysPath, "class/power_supply/BAT0/charge_control_end_threshold")); err == nil {
		if v, parseErr := strconv.Atoi(threshRaw); parseErr == nil {
			ps.ChargeEndThreshold = v
		}
	}

	if len(errs) > 0 {
		return ps, fmt.Errorf("power: %s", strings.Join(errs, "; "))
	}
	return ps, nil
}

func (c *LinuxCollector) readLidState() (string, error) {
	raw, err := readTrimmed(filepath.Join(c.cfg.ProcPath, "acpi/button/lid/LID/state"))
	if err != nil {
		return "", fmt.Errorf("lid: %w", err)
	}
	// Format: "state:      closed"
	parts := strings.Fields(raw)
	if len(parts) >= 2 {
		return strings.ToLower(parts[len(parts)-1]), nil
	}
	return strings.ToLower(raw), nil
}

func (c *LinuxCollector) readUptime() (float64, error) {
	raw, err := readTrimmed(filepath.Join(c.cfg.ProcPath, "uptime"))
	if err != nil {
		return 0, fmt.Errorf("uptime: %w", err)
	}
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return 0, fmt.Errorf("uptime: empty")
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, fmt.Errorf("uptime: %w", err)
	}
	return v, nil
}

func (c *LinuxCollector) readCPU() (CPUStats, error) {
	var stats CPUStats
	var errs []string

	// 1. CPU usage % from /proc/stat delta between polls.
	statData, err := os.ReadFile(filepath.Join(c.cfg.ProcPath, "stat"))
	if err != nil {
		errs = append(errs, "stat: "+err.Error())
	} else {
		total, idle, parseErr := parseProcStatCPU(string(statData))
		if parseErr != nil {
			errs = append(errs, "stat: "+parseErr.Error())
		} else {
			c.mu.Lock()
			if c.hasPrevTick && total > c.prevTotal {
				deltaTotal := float64(total - c.prevTotal)
				deltaIdle := float64(idle - c.prevIdle)
				usage := (deltaTotal - deltaIdle) / deltaTotal * 100
				if usage < 0 {
					usage = 0
				}
				if usage > 100 {
					usage = 100
				}
				stats.UsagePercent = round1(usage)
			}
			c.prevTotal = total
			c.prevIdle = idle
			c.hasPrevTick = true
			c.mu.Unlock()
		}
	}

	// 2. Load averages from /proc/loadavg.
	loadRaw, err := readTrimmed(filepath.Join(c.cfg.ProcPath, "loadavg"))
	if err != nil {
		errs = append(errs, "loadavg: "+err.Error())
	} else {
		fields := strings.Fields(loadRaw)
		if len(fields) >= 3 {
			stats.Load1, _ = strconv.ParseFloat(fields[0], 64)
			stats.Load5, _ = strconv.ParseFloat(fields[1], 64)
			stats.Load15, _ = strconv.ParseFloat(fields[2], 64)
		}
	}

	if len(errs) > 0 {
		return stats, fmt.Errorf("cpu: %s", strings.Join(errs, "; "))
	}
	return stats, nil
}

func parseProcStatCPU(content string) (total uint64, idle uint64, err error) {
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)
		// cpu user nice system idle iowait irq softirq steal ...
		if len(fields) < 5 {
			return 0, 0, fmt.Errorf("unexpected cpu line")
		}
		for i := 1; i < len(fields); i++ {
			v, parseErr := strconv.ParseUint(fields[i], 10, 64)
			if parseErr != nil {
				continue
			}
			total += v
			// index 4 = idle, index 5 = iowait
			if i == 4 || i == 5 {
				idle += v
			}
		}
		return total, idle, nil
	}
	return 0, 0, fmt.Errorf("cpu summary line not found")
}

func (c *LinuxCollector) readMemInfo() (MemoryStats, error) {
	f, err := os.Open(filepath.Join(c.cfg.ProcPath, "meminfo"))
	if err != nil {
		return MemoryStats{}, fmt.Errorf("meminfo: %w", err)
	}
	defer f.Close()

	var totalKB, availKB uint64
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			totalKB, _ = strconv.ParseUint(fields[1], 10, 64)
		case "MemAvailable:":
			availKB, _ = strconv.ParseUint(fields[1], 10, 64)
		}
	}
	totalBytes := totalKB * 1024
	availBytes := availKB * 1024
	usedBytes := uint64(0)
	if totalBytes >= availBytes {
		usedBytes = totalBytes - availBytes
	}
	usedPct := 0.0
	if totalBytes > 0 {
		usedPct = round1(float64(usedBytes) / float64(totalBytes) * 100)
	}
	return MemoryStats{
		TotalBytes:     totalBytes,
		UsedBytes:      usedBytes,
		AvailableBytes: availBytes,
		UsedPercent:    usedPct,
	}, nil
}

// readTemps dynamically matches hwmon directories by their `name` file
// (k10temp -> Tctl, amdgpu -> edge, nvme -> Composite) because hwmonN numbers can shift across reboots.
func (c *LinuxCollector) readTemps() (TempStats, error) {
	var ts TempStats
	hwmonDir := filepath.Join(c.cfg.SysPath, "class/hwmon")
	entries, err := os.ReadDir(hwmonDir)
	if err != nil {
		return ts, fmt.Errorf("hwmon: %w", err)
	}

	for _, entry := range entries {
		dir := filepath.Join(hwmonDir, entry.Name())
		name, err := readTrimmed(filepath.Join(dir, "name"))
		if err != nil {
			continue
		}
		switch name {
		case "k10temp":
			if v, ok := readHwmonTempByLabel(dir, "Tctl"); ok {
				ts.CPUC = &v
			}
		case "amdgpu":
			if v, ok := readHwmonTempByLabel(dir, "edge"); ok {
				ts.GPUC = &v
			}
		case "nvme":
			if v, ok := readHwmonTempByLabel(dir, "Composite"); ok {
				ts.NVMeC = &v
			}
		}
	}
	return ts, nil
}

func readHwmonTempByLabel(hwmonDir, wantLabel string) (float64, bool) {
	labels, _ := filepath.Glob(filepath.Join(hwmonDir, "temp*_label"))
	for _, labelPath := range labels {
		lbl, err := readTrimmed(labelPath)
		if err != nil || !strings.EqualFold(lbl, wantLabel) {
			continue
		}
		inputPath := strings.TrimSuffix(labelPath, "_label") + "_input"
		if v, ok := readMilliCelsius(inputPath); ok {
			return v, true
		}
	}
	// Fallback to temp1_input if label file is missing on a kernel update.
	return readMilliCelsius(filepath.Join(hwmonDir, "temp1_input"))
}

func readMilliCelsius(path string) (float64, bool) {
	raw, err := readTrimmed(path)
	if err != nil {
		return 0, false
	}
	milli, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, false
	}
	return round1(milli / 1000.0), true
}

func readTrimmed(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}
