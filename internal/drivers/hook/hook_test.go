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

// The address a redirect leads to does not learn the secret URL. Go sends
// it as Referer unless the way leads from https to http.
func TestRedirectHidesURL(t *testing.T) {
	calls := map[string]func(url string) error{
		"get":  func(url string) error { return Get(context.Background(), url) },
		"post": func(url string) error { return PostJSON(context.Background(), url, "x") },
	}
	for name, call := range calls {
		for _, r := range redirects(t) {
			t.Run(name+" "+r.name, func(t *testing.T) {
				*r.seen = nil
				if err := call(r.url); err != nil {
					t.Fatal(err)
				}
				if *r.seen == nil {
					t.Fatal("target not called")
				}
				if ref := r.seen.Get("Referer"); ref != "" {
					t.Errorf("Referer = %q", ref)
				}
			})
		}
	}
}

// redirect is a secret URL whose server sends the caller elsewhere; seen
// holds the headers that arrive there.
type redirect struct {
	name, url string
	seen      *http.Header
}

// redirects leads to the same host, another host, twice on, and from https
// to http. The default transport trusts the test certificate meanwhile.
func redirects(t *testing.T) []redirect {
	t.Helper()
	seen := new(http.Header)
	target := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		*seen = r.Header.Clone()
	}))
	t.Cleanup(target.Close)
	other := strings.Replace(target.URL, "127.0.0.1", "localhost", 1)

	to := func(url string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, url, http.StatusTemporaryRedirect)
		}
	}
	same := http.NewServeMux()
	same.HandleFunc("/push/", to("/moved"))
	same.HandleFunc("/moved", func(_ http.ResponseWriter, r *http.Request) { *seen = r.Header.Clone() })

	tls := httptest.NewTLSServer(to(other))
	t.Cleanup(tls.Close)
	old := http.DefaultTransport
	http.DefaultTransport = tls.Client().Transport
	t.Cleanup(func() { http.DefaultTransport = old })

	return []redirect{
		{"same host", serve(t, same.ServeHTTP), seen},
		{"other host", serve(t, to(other)), seen},
		{"two steps", serve(t, to(serve(t, to(other)))), seen},
		{"https to http", tls.URL + secret, seen},
	}
}

// A server that redirects forever is given up.
func TestRedirectLoop(t *testing.T) {
	hits := 0
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		hits++
		http.Redirect(w, r, r.URL.String(), http.StatusFound)
	})

	err := Get(context.Background(), url)
	if !errors.Is(err, ErrFailed) || hits != 10 {
		t.Fatalf("err = %v after %d calls", err, hits)
	}
	wantNoSecret(t, err, url)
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
