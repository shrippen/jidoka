// Package hook calls a webhook whose URL is a secret.
//
//	Get      ──► GET  {url}
//	PostJSON ──► POST {url}  JSON body
//
// The URL carries a token, so no error holds any part of it: url.Error and
// parse errors repeat it, and are replaced by fixed words.
package hook

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

const contentType = "application/json"

// The kinds of failure besides a Refused answer.
var (
	ErrBadURL = errors.New("hook: bad URL")
	ErrFailed = errors.New("hook: request failed")
)

// Refused is an answer with status 400 or above.
type Refused struct {
	Status int
}

func (r Refused) Error() string {
	return fmt.Sprintf("hook: refused with status %d", r.Status)
}

// Get calls url. ctx sets the timeout.
func Get(ctx context.Context, url string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return ErrBadURL
	}

	return send(req)
}

// PostJSON posts v as JSON to url. ctx sets the timeout.
func PostJSON(ctx context.Context, url string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return ErrFailed
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return ErrBadURL
	}
	req.Header.Set("Content-Type", contentType)

	return send(req)
}

// send does req, following redirects, and judges the status. It does not
// read the answer: a server that keeps it open would hold up the caller.
func send(req *http.Request) error {
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return ErrFailed
	}
	defer resp.Body.Close()

	if resp.StatusCode >= http.StatusBadRequest {
		return Refused{Status: resp.StatusCode}
	}

	return nil
}
