package beat

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	every = time.Minute
	token = "s3cr3t-token"
)

var start = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

// monitor counts the beats and answers each with status.
func monitor(t *testing.T, status int) (*httptest.Server, *int) {
	hits := new(int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/push/"+token {
			t.Errorf("request: %s %s", r.Method, r.URL.Path)
		}
		*hits++
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)

	return srv, hits
}

func captureLog(t *testing.T) *bytes.Buffer {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	return &buf
}

// sender beats to url.
func sender(url string) *Sender {
	return New(func() string { return url })
}

func TestTickSendsWhenDue(t *testing.T) {
	srv, hits := monitor(t, http.StatusOK)
	s := sender(srv.URL + "/push/" + token)
	logs := captureLog(t)

	steps := []struct {
		after time.Duration
		want  int
	}{
		{0, 1},
		{every - time.Second, 1},
		{every, 2},
		{every + time.Second, 2},
		{2 * every, 3},
	}
	for _, step := range steps {
		s.Tick(context.Background(), start.Add(step.after), every)
		if *hits != step.want {
			t.Fatalf("after %s: %d beats, want %d", step.after, *hits, step.want)
		}
	}

	if logs.Len() != 0 {
		t.Errorf("log: %s", logs)
	}
}

func TestTickOff(t *testing.T) {
	srv, hits := monitor(t, http.StatusOK)

	for _, off := range []time.Duration{0, -every} {
		sender(srv.URL+"/push/"+token).Tick(context.Background(), start, off)
	}

	// Without a URL nothing is sent and the beat stays due.
	url := ""
	s := New(func() string { return url })
	s.Tick(context.Background(), start, every)
	if *hits != 0 {
		t.Fatalf("%d beats while off", *hits)
	}

	url = srv.URL + "/push/" + token
	s.Tick(context.Background(), start.Add(time.Second), every)
	if *hits != 1 {
		t.Fatalf("%d beats after the URL was set", *hits)
	}
}

func TestTickRefused(t *testing.T) {
	srv, hits := monitor(t, http.StatusForbidden)
	s := sender(srv.URL + "/push/" + token)
	logs := captureLog(t)

	s.Tick(context.Background(), start, every)
	s.Tick(context.Background(), start.Add(time.Second), every)
	if *hits != 1 {
		t.Fatalf("%d beats, want no retry before due", *hits)
	}
	wantLog(t, logs, `msg="heartbeat refused" status=403`)

	s.Tick(context.Background(), start.Add(every), every)
	if *hits != 2 {
		t.Fatalf("%d beats, want a retry when due", *hits)
	}
}

func TestTickFailed(t *testing.T) {
	srv, _ := monitor(t, http.StatusOK)
	srv.Close()
	s := sender(srv.URL + "/push/" + token)
	logs := captureLog(t)

	s.Tick(context.Background(), start, every)
	s.Tick(context.Background(), start.Add(time.Second), every)
	wantLog(t, logs, `msg="heartbeat failed"`)
}

func TestTickBadURL(t *testing.T) {
	logs := captureLog(t)

	sender("http://monitor.test/\x7f"+token).Tick(context.Background(), start, every)
	wantLog(t, logs, `msg="heartbeat: bad URL"`)
}

// wantLog expects exactly one line holding want and nothing of the URL.
func wantLog(t *testing.T, logs *bytes.Buffer, want string) {
	t.Helper()
	out := logs.String()

	if strings.Count(out, "\n") != 1 || !strings.Contains(out, want) {
		t.Errorf("log = %q, want one line with %s", out, want)
	}
	for _, part := range []string{token, "/push/", "127.0.0.1", "monitor.test"} {
		if strings.Contains(out, part) {
			t.Errorf("log holds %q: %s", part, out)
		}
	}
}
