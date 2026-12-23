package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"ideacosmic-linux-srv-dashboard/internal/alert"
	"ideacosmic-linux-srv-dashboard/internal/metrics"
	"ideacosmic-linux-srv-dashboard/internal/monitor"
	"ideacosmic-linux-srv-dashboard/internal/server"
)

func main() {
	addr := envOr("ADDR", ":8080")
	sysPath := envOr("SYS_PATH", "/host/sys")
	procPath := envOr("PROC_PATH", "/host/proc")
	rootPath := envOr("ROOT_PATH", "/host/root")
	webhookURL := os.Getenv("ALERT_WEBHOOK_URL")

	pollInterval := 2 * time.Second
	if raw := os.Getenv("POLL_INTERVAL"); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d >= 500*time.Millisecond {
			pollInterval = d
		}
	}

	// Automatically fall back to MockCollector on non-Linux hosts (e.g., macOS development)
	// unless MOCK_MODE is explicitly set to "false".
	useMock := shouldUseMock(os.Getenv("MOCK_MODE"))

	var (
		collector metrics.Collector
		mockCol   *metrics.MockCollector
	)
	if useMock {
		mockCol = metrics.NewMockCollector()
		collector = mockCol
		log.Printf("starting in MOCK mode (macOS/dev simulation)")
	} else {
		collector = metrics.NewLinuxCollector(metrics.LinuxConfig{
			SysPath:  sysPath,
			ProcPath: procPath,
			RootPath: rootPath,
		})
		log.Printf("starting in LINUX mode (sys=%s proc=%s root=%s)", sysPath, procPath, rootPath)
	}

	notifier := alert.NewWebhookNotifier(webhookURL)
	if webhookURL != "" {
		log.Printf("webhook alerting enabled")
	}

	mon := monitor.New(collector, notifier, pollInterval)
	handler := server.New(mon, mockCol)

	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go mon.Run(ctx)

	go func() {
		log.Printf("dashboard listening on http://localhost%s", displayPort(addr))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server failed: %v", err)
		}
	}()

	<-ctx.Done()
	log.Printf("shutting down gracefully...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("graceful shutdown error: %v", err)
	}
}

func shouldUseMock(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "1", "yes":
		return true
	case "false", "0", "no":
		return false
	default:
		return runtime.GOOS != "linux"
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func displayPort(addr string) string {
	if strings.HasPrefix(addr, ":") {
		return addr
	}
	return " (" + addr + ")"
}
