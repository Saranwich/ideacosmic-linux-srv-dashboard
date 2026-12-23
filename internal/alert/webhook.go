package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"ideacosmic-linux-srv-dashboard/internal/metrics"
)

// Notifier delivers alert events (e.g., AC power loss) to an external channel.
type Notifier interface {
	Notify(ctx context.Context, ev metrics.Event, snap metrics.Snapshot)
}

// NoopNotifier logs alerts locally when no ALERT_WEBHOOK_URL is configured.
type NoopNotifier struct{}

func (NoopNotifier) Notify(_ context.Context, ev metrics.Event, _ metrics.Snapshot) {
	log.Printf("[alert/%s] %s: %s", ev.Severity, ev.Type, ev.Message)
}

// WebhookNotifier sends HTTP POST notifications to Discord, ntfy, or any JSON webhook.
type WebhookNotifier struct {
	URL    string
	Client *http.Client
}

func NewWebhookNotifier(url string) Notifier {
	url = strings.TrimSpace(url)
	if url == "" {
		return NoopNotifier{}
	}
	return &WebhookNotifier{
		URL:    url,
		Client: &http.Client{Timeout: 5 * time.Second},
	}
}

func (w *WebhookNotifier) Notify(ctx context.Context, ev metrics.Event, snap metrics.Snapshot) {
	log.Printf("[alert/%s] %s: %s", ev.Severity, ev.Type, ev.Message)

	go func() {
		reqCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()

		body, contentType, err := w.buildPayload(ev, snap)
		if err != nil {
			log.Printf("alert marshal error: %v", err)
			return
		}

		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, w.URL, bytes.NewReader(body))
		if err != nil {
			log.Printf("alert request error: %v", err)
			return
		}
		req.Header.Set("Content-Type", contentType)

		resp, err := w.Client.Do(req)
		if err != nil {
			log.Printf("alert webhook failed: %v", err)
			return
		}
		defer resp.Body.Close()

		if resp.StatusCode >= 300 {
			log.Printf("alert webhook returned status %d", resp.StatusCode)
		}
	}()
}

func (w *WebhookNotifier) buildPayload(ev metrics.Event, snap metrics.Snapshot) ([]byte, string, error) {
	prefix := "[INFO]"
	if ev.Severity == "critical" {
		prefix = "[CRITICAL]"
	} else if ev.Severity == "warn" {
		prefix = "[WARN]"
	}
	text := fmt.Sprintf("%s %s — %s (Battery: %d%%, Lid: %s)",
		prefix, snap.Hostname, ev.Message, snap.Power.BatteryPercent, snap.LidState)

	// Discord webhooks expect {"content": "..."}.
	if strings.Contains(w.URL, "discord.com/api/webhooks") || strings.Contains(w.URL, "discordapp.com/api/webhooks") {
		b, err := json.Marshal(map[string]string{"content": text})
		return b, "application/json", err
	}

	// Generic structured JSON webhook payload.
	b, err := json.Marshal(map[string]any{
		"hostname":        snap.Hostname,
		"event":           ev,
		"ac_online":       snap.Power.ACOnline,
		"battery_percent": snap.Power.BatteryPercent,
		"lid_state":       snap.LidState,
		"text":            text,
	})
	return b, "application/json", err
}
