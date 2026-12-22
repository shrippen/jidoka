// Package andon tells Andon about a job's state change (I6), so Andon drops
// its cache and shows the hint at once. Andon does not need it, Jidoka does
// not wait for it (I9).
//
//	Notify(job, state) ──changed?──go──► POST secret ANDON_HOOK_URL {"source","job","state"}
//
// The URL is a secret (Z5): it carries Andon's signature and is never logged.
package andon

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"jidoka/internal/drivers/hook"
	"jidoka/internal/model"
)

const (
	callTimeout = 5 * time.Second
	// maxInFlight bounds the calls in the air: a dead Andon must not pile
	// up goroutines.
	maxInFlight = 8

	source = "jidoka"
)

// Notifier posts to Andon.
type Notifier struct {
	// URL returns the hook URL; "" means not configured.
	url   func() string
	slots chan struct{}

	// states: last state of each job, to send changes only (I6).
	mu     sync.Mutex
	states map[string]model.JobState
}

// New returns a notifier reading its URL through url.
func New(url func() string) *Notifier {
	return &Notifier{
		url:    url,
		slots:  make(chan struct{}, maxInFlight),
		states: map[string]model.JobState{},
	}
}

// body is what Andon receives.
type body struct {
	Source string         `json:"source"`
	Job    string         `json:"job"`
	State  model.JobState `json:"state"`
}

// Notify reports that job is now in state, if that differs from the last
// one seen in this process, so Andon's tile follows at once. After a
// restart the first result of each job is sent once; Andon only drops its
// cache, so that is harmless. "" is no state. It returns at once; the call
// runs in the background and a failure is only logged. Without the secret
// nothing happens.
func (n *Notifier) Notify(jobID string, state model.JobState) {
	if state == "" || !n.changed(jobID, state) {
		return
	}

	url := n.url()
	if url == "" {
		return
	}

	select {
	case n.slots <- struct{}{}:
	default:
		slog.Warn("andon hook: too many calls in flight, dropped")
		return
	}

	go func() {
		defer func() { <-n.slots }()
		n.post(url, body{Source: source, Job: jobID, State: state})
	}()
}

// changed remembers state and reports whether it is new for the job.
func (n *Notifier) changed(jobID string, state model.JobState) bool {
	n.mu.Lock()
	defer n.mu.Unlock()

	same := n.states[jobID] == state
	n.states[jobID] = state

	return !same
}

// post sends b and logs a failure. The URL is a secret: never log it.
func (n *Notifier) post(url string, b body) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()

	err := hook.PostJSON(ctx, url, b)
	var refused hook.Refused
	switch {
	case errors.Is(err, hook.ErrBadURL):
		slog.Warn("andon hook: bad URL")
	case errors.As(err, &refused):
		slog.Warn("andon hook refused", "status", refused.Status)
	case err != nil:
		slog.Warn("andon hook failed")
	}
}
