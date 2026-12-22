package hook

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	token  = "s3cr3t-token"
	secret = "/push/" + token + "?sig=" + token
)

// serve runs h for the length of the test and returns its secret URL.
func serve(t *testing.T, h http.HandlerFunc) string {
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	return srv.URL + secret
}

func TestRequests(t *testing.T) {
	var method, ctype, body string
	url := serve(t, func(_ http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		method, ctype, body = r.Method, r.Header.Get("Content-Type"), string(raw)
	})

	if err := Get(context.Background(), url); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodGet || ctype != "" || body != "" {
		t.Errorf("get: %q %q %q", method, ctype, body)
	}

	if err := PostJSON(context.Background(), url, map[string]string{"job": "backup"}); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || ctype != "application/json" || body != `{"job":"backup"}` {
		t.Errorf("post: %q %q %q", method, ctype, body)
	}
}

func TestFollowsRedirect(t *testing.T) {
	hit := false
	target := serve(t, func(http.ResponseWriter, *http.Request) { hit = true })
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target, http.StatusFound)
	})

	if err := Get(context.Background(), url); err != nil || !hit {
		t.Fatalf("err = %v, hit = %t", err, hit)
	}
}

func TestTimeout(t *testing.T) {
	release := make(chan struct{})
	url := serve(t, func(http.ResponseWriter, *http.Request) { <-release })
	t.Cleanup(func() { close(release) })

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	err := Get(ctx, url)
	if !errors.Is(err, ErrFailed) {
		t.Fatalf("err = %v", err)
	}
	wantNoSecret(t, err, url)
}

// A server that sends its status and keeps the answer open does not hold up
// the caller, which is the main loop for the heartbeat.
func TestOpenAnswer(t *testing.T) {
	release := make(chan struct{})
	url := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-release
	})
	t.Cleanup(func() { close(release) })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	start := time.Now()
	if err := Get(ctx, url); err != nil || time.Since(start) > time.Second {
		t.Fatalf("err = %v after %s", err, time.Since(start))
	}
}

func TestFailuresHideURL(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()

	cases := []struct {
		name, url string
		want      error
	}{
		{"bad URL", "http://hook.test/\x7f" + token, ErrBadURL},
		{"unknown scheme", "ftp://hook.test" + secret, ErrFailed},
		{"connection refused", gone.URL + secret, ErrFailed},
		{"status 500", serve(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}), Refused{Status: http.StatusInternalServerError}},
		{"redirect to a bad address", serve(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "http://hook.test:bad"+secret)
			w.WriteHeader(http.StatusFound)
		}), ErrFailed},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, err := range []error{
				Get(context.Background(), c.url),
				PostJSON(context.Background(), c.url, "x"),
			} {
				if !errors.Is(err, c.want) {
					t.Fatalf("err = %v, want %v", err, c.want)
				}
				wantNoSecret(t, err, c.url)
			}
		})
	}
}

// wantNoSecret expects err to name neither token, path nor host of url.
func wantNoSecret(t *testing.T, err error, url string) {
	t.Helper()
	_, rest, _ := strings.Cut(url, "://")
	host, _, _ := strings.Cut(rest, "/")

	for _, part := range []string{token, "/push/", host, "hook.test"} {
		if strings.Contains(err.Error(), part) {
			t.Errorf("error holds %q: %v", part, err)
		}
	}
}
