// Package andon tells Andon about a job's state change (I6), so Andon drops
// its cache and shows the hint at once. Andon does not need it, Jidoka does
// not wait for it (I9).
//
//	Notify(job, state) ──changed?──go──► POST secret ANDON_HOOK_URL {"source","job","state"}
//
// The URL is a secret (Z5): it carries Andon's signature and is never logged.
package andon

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"jidoka/internal/model"
)

const (
	callTimeout = 5 * time.Second
	// maxInFlight bounds the calls in the air: a dead Andon must not pile
	// up goroutines.
	maxInFlight = 8

	source      = "jidoka"
	contentType = "application/json"
)

// Notifier posts to Andon.
type Notifier struct {
	// URL returns the hook URL; "" means not configured.
	url    func() string
	client *http.Client
	slots  chan struct{}

	// states: last state of each job, to send changes only (I6).
	mu     sync.Mutex
	states map[string]model.JobState
}

// New returns a notifier reading its URL through url.
func New(url func() string) *Notifier {
	return &Notifier{
		url:    url,
		client: &http.Client{Timeout: callTimeout},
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

func (n *Notifier) post(url string, b body) {
	raw, err := json.Marshal(b)
	if err != nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		slog.Warn("andon hook: bad URL")
		return
	}
	req.Header.Set("Content-Type", contentType)

	resp, err := n.client.Do(req)
	if err != nil {
		// The error text holds the URL, and the URL is a secret.
		slog.Warn("andon hook failed")
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<10))

	if resp.StatusCode >= http.StatusBadRequest {
		slog.Warn("andon hook refused", "status", resp.StatusCode)
	}
}
