package metrics

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFixture(t *testing.T, base, rel, content string) {
	t.Helper()
	full := filepath.Join(base, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func TestLinuxCollector_ParsesIdeacosmicSrvPaths(t *testing.T) {
	root := t.TempDir()
	sysPath := filepath.Join(root, "sys")
	procPath := filepath.Join(root, "proc")

	// Power supply fixtures matching ideacosmic-srv (ASUS 60% charge limit quirk)
	writeFixture(t, sysPath, "class/power_supply/AC0/online", "1\n")
	writeFixture(t, sysPath, "class/power_supply/BAT0/capacity", "60\n")
	writeFixture(t, sysPath, "class/power_supply/BAT0/status", "Not charging\n")
	writeFixture(t, sysPath, "class/power_supply/BAT0/charge_control_end_threshold", "60\n")

	// Dynamic hwmon fixtures (intentionally shuffled hwmon indices)
	writeFixture(t, sysPath, "class/hwmon/hwmon4/name", "k10temp\n")
	writeFixture(t, sysPath, "class/hwmon/hwmon4/temp1_label", "Tctl\n")
	writeFixture(t, sysPath, "class/hwmon/hwmon4/temp1_input", "51250\n")

	writeFixture(t, sysPath, "class/hwmon/hwmon2/name", "amdgpu\n")
	writeFixture(t, sysPath, "class/hwmon/hwmon2/temp1_label", "edge\n")
	writeFixture(t, sysPath, "class/hwmon/hwmon2/temp1_input", "42000\n")

	writeFixture(t, sysPath, "class/hwmon/hwmon0/name", "nvme\n")
	writeFixture(t, sysPath, "class/hwmon/hwmon0/temp1_label", "Composite\n")
	writeFixture(t, sysPath, "class/hwmon/hwmon0/temp1_input", "39850\n")

	// Proc fixtures
	writeFixture(t, procPath, "sys/kernel/hostname", "ideacosmic-srv\n")
	writeFixture(t, procPath, "acpi/button/lid/LID/state", "state:      closed\n")
	writeFixture(t, procPath, "uptime", "86412.50 172000.00\n")
	writeFixture(t, procPath, "loadavg", "0.24 0.31 0.28 1/312 4512\n")
	writeFixture(t, procPath, "meminfo", "MemTotal:       15728640 kB\nMemFree:         2000000 kB\nMemAvailable:   11534336 kB\n")
	writeFixture(t, procPath, "stat", "cpu  1000 0 500 8500 0 0 0 0 0 0\n")

	col := NewLinuxCollector(LinuxConfig{
		SysPath:  sysPath,
		ProcPath: procPath,
		RootPath: root,
	})

	// First collect seeds CPU tick baseline.
	snap1 := col.Collect()
	if len(snap1.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", snap1.Warnings)
	}
	if snap1.Hostname != "ideacosmic-srv" {
		t.Errorf("hostname = %q, want ideacosmic-srv", snap1.Hostname)
	}
	if !snap1.Power.ACOnline {
		t.Errorf("ACOnline = false, want true")
	}
	if snap1.Power.BatteryPercent != 60 || snap1.Power.BatteryStatus != "Not charging" || snap1.Power.ChargeEndThreshold != 60 {
		t.Errorf("unexpected power stats: %+v", snap1.Power)
	}
	if snap1.LidState != "closed" {
		t.Errorf("lid = %q, want closed", snap1.LidState)
	}
	if snap1.Temps.CPUC == nil || *snap1.Temps.CPUC != 51.3 {
		t.Errorf("cpu temp = %v, want 51.3", snap1.Temps.CPUC)
	}
	if snap1.Temps.GPUC == nil || *snap1.Temps.GPUC != 42.0 {
		t.Errorf("gpu temp = %v, want 42.0", snap1.Temps.GPUC)
	}
	if snap1.Temps.NVMeC == nil || *snap1.Temps.NVMeC != 39.9 {
		t.Errorf("nvme temp = %v, want 39.9", snap1.Temps.NVMeC)
	}
	if snap1.Memory.UsedPercent != 26.7 {
		t.Errorf("mem used pct = %v, want 26.7", snap1.Memory.UsedPercent)
	}

	// Second collect advances CPU ticks: +250 busy, +750 idle => 25.0% CPU usage.
	writeFixture(t, procPath, "stat", "cpu  1200 0 550 9250 0 0 0 0 0 0\n")
	// Also simulate AC unplugged!
	writeFixture(t, sysPath, "class/power_supply/AC0/online", "0\n")
	writeFixture(t, sysPath, "class/power_supply/BAT0/status", "Discharging\n")

	snap2 := col.Collect()
	if snap2.CPU.UsagePercent != 25.0 {
		t.Errorf("cpu usage = %v, want 25.0", snap2.CPU.UsagePercent)
	}
	if snap2.Power.ACOnline {
		t.Errorf("ACOnline = true after unplug, want false")
	}
}
