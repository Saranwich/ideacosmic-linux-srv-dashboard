# ideacosmic-linux-srv-dashboard

Personal realtime server monitoring dashboard written in Go (zero external dependencies, single-binary monolith) for `ideacosmic-srv` (ASUSTeK Vivobook `M1502IA` running headless Debian 13).

## What It Monitors
- **AC Power Truth:** `/sys/class/power_supply/AC0/online` (`1` = plugged in, `0` = power lost) — intentionally ignores `BAT0/status == "Not charging"` false alarms caused by the 60% ASUS charge threshold.
- **Battery & Lid:** `BAT0/capacity`, `BAT0/status`, `BAT0/charge_control_end_threshold`, and `/proc/acpi/button/lid/LID/state`.
- **Temperatures (dynamic `hwmon*/name` matching):** `k10temp` (`Tctl`), `amdgpu` (`edge`), `nvme` (`Composite`).
- **System Resources:** CPU usage % (`/proc/stat` tick delta), load avg, RAM (`/proc/meminfo`), uptime (`/proc/uptime`), and NVMe disk usage (`/`).
- **Realtime Updates & Alerts:** Live SSE stream (`/api/events`), recent state-transition event log, and optional Discord/JSON webhook alerts on AC power loss/restore.

## Local Development (macOS)
On non-Linux machines, `go run .` automatically runs in **Mock Mode** so you can test the UI and click **Toggle AC Power** to simulate a dorm power outage:

```bash
go run .
# Open http://localhost:8080
```

Run tests:
```bash
go test -v ./...
```

## Deploy on `ideacosmic-srv` (Docker Compose + Tailscale)
1. Clone this repository into `/home/ideacosmic/stacks/ideacosmic-linux-srv-dashboard`:
   ```bash
   cd /home/ideacosmic/stacks
   git clone https://github.com/Saranwich/ideacosmic-linux-srv-dashboard.git ideacosmic-linux-srv-dashboard
   cd ideacosmic-linux-srv-dashboard
   ```
2. *(Optional)* Configure instant Discord/webhook alerts:
   ```bash
   cp .env.example .env
   nano .env
   ```
3. Build and start the container (builds natively for `linux/amd64` on the server):
   ```bash
   docker compose up -d --build
   ```
4. Verify locally on the server:
   ```bash
   curl -s http://127.0.0.1:8080/health
   curl -s http://127.0.0.1:8080/api/status
   ```
5. Expose privately over **Tailscale** with automatic HTTPS (never exposed to dorm LAN):
   ```bash
   sudo tailscale serve --bg 8080
   ```
   Then open `https://ideacosmic-srv.<your-tailnet>.ts.net` from your MacBook or phone.

## Project Structure (For Studying Later)
- `main.go` — Configuration, server startup, timeouts, and graceful shutdown.
- `internal/metrics/` — `Collector` interface, real Linux `/sys` + `/proc` parser, and macOS `MockCollector`.
- `internal/monitor/` — Background polling goroutine, history ring buffer, power-loss transition detector, and SSE pub/sub.
- `internal/alert/` — Optional webhook notifier.
- `internal/server/` — `net/http` `ServeMux`, JSON/SSE handlers, and embedded `web/index.html`.
