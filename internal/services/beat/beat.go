// Package beat sends Jidoka's own heartbeat to a push monitor (B7), so a
// dead Jidoka or a dead ploetze shows up outside: Uptime Kuma on eredin
// expects a GET every Settings.Heartbeat and alarms when it stops.
//
//	every Settings.Heartbeat ──GET──► secret HEARTBEAT_URL (Uptime Kuma push)
package beat

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"jidoka/internal/drivers/hook"
)

const sendTimeout = 10 * time.Second

// Sender sends the heartbeat when it is due.
type Sender struct {
	// URL returns the push URL; "" means not configured.
	URL  func() string
	last time.Time
}

// New returns a sender reading its URL through url.
func New(url func() string) *Sender {
	return &Sender{URL: url}
}

// Tick sends one beat when every has passed since the last one. A
// failed send is logged and retried on the next due tick; the monitor
// alarms anyway when beats stop.
func (s *Sender) Tick(ctx context.Context, now time.Time, every time.Duration) {
	if every <= 0 || now.Sub(s.last) < every {
		return
	}

	url := s.URL()
	if url == "" {
		return
	}
	s.last = now

	s.send(ctx, url)
}

// send calls the monitor and logs a failure. The URL carries the monitor's
// token: never log it.
func (s *Sender) send(ctx context.Context, url string) {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()

	err := hook.Get(ctx, url)
	var refused hook.Refused
	switch {
	case errors.Is(err, hook.ErrBadURL):
		slog.Warn("heartbeat: bad URL")
	case errors.As(err, &refused):
		slog.Warn("heartbeat refused", "status", refused.Status)
	case err != nil:
		slog.Warn("heartbeat failed")
	}
}
