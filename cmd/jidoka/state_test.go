package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"jidoka/internal/crypto"
	"jidoka/internal/model"
	"jidoka/internal/services/alerts"
	"jidoka/internal/services/secrets"
	"jidoka/internal/services/watch"
)

const (
	hookWait  = 3 * time.Second
	hookQuiet = 100 * time.Millisecond
)

// put writes one file of a jobs folder.
func put(t *testing.T, dir, rel, body string) {
	t.Helper()

	path := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// boot builds and starts an app on jobsDir.
func boot(t *testing.T, jobsDir string) *app {
	t.Helper()
	t.Setenv(envData, t.TempDir())
	t.Setenv(envJobs, jobsDir)
	t.Setenv(envKey, "test-master-key")
	t.Cleanup(func() { crypto.Init(nil) })

	a, err := build()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.db.Close() })
	if err := a.start(); err != nil {
		t.Fatal(err)
	}
	return a
}

// I6: Andon hears of a job's state once per change; aborted and skipped
// runs are no state.
func TestAndonState(t *testing.T) {
	got := make(chan string, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var b struct{ Job, State string }
		_ = json.NewDecoder(r.Body).Decode(&b)
		got <- b.Job + " " + b.State
	}))
	defer srv.Close()

	dir := t.TempDir()
	put(t, dir, "a/job.toml", "run = \"run.sh\"\nschedule = \"0 6 * * *\"\n")
	put(t, dir, "a/run.sh", "#!/bin/sh\n")
	put(t, dir, "borg/watch.toml", "period = \"1h\"\ngrace = \"5m\"\n")

	a := boot(t, dir)
	if err := a.secrets.Set(secrets.AndonHookURL, srv.URL, "test"); err != nil {
		t.Fatal(err)
	}

	sent := func(want string) {
		t.Helper()
		select {
		case s := <-got:
			if s != want {
				t.Fatalf("sent %q, want %q", s, want)
			}
		case <-time.After(hookWait):
			t.Fatalf("nothing sent, want %q", want)
		}
	}
	quiet := func() {
		t.Helper()
		select {
		case s := <-got:
			t.Fatalf("sent %q", s)
		case <-time.After(hookQuiet):
		}
	}
	end := func(st model.RunState) {
		job := a.jobs.Current().Jobs["a"]
		a.final(job, model.Run{Job: job.ID, State: st, Started: time.Now(), Ended: time.Now()})
	}

	end(model.RunFail)
	sent("a fail")
	end(model.RunFail)
	end(model.RunAborted)
	end(model.RunSkipped)
	end(model.RunFail)
	quiet()
	end(model.RunTimeout)
	sent("a timeout")
	end(model.RunOK)
	sent("a ok")
	end(model.RunOK)
	quiet()

	a.watch.Tick(time.Now().Add(2 * time.Hour))
	sent("borg missed")

	token, err := a.watch.Token("borg")
	if err != nil {
		t.Fatal(err)
	}
	ping := func(kind watch.PingKind) {
		t.Helper()
		if err := a.watch.Ping(token, kind, "", "127.0.0.1"); err != nil {
			t.Fatal(err)
		}
	}

	ping(watch.PingFail)
	sent("borg fail")
	ping(watch.PingFail)
	quiet()
	ping(watch.PingOK)
	sent("borg ok")
}

// J20, O9: a broken file is trouble until it loads; the trouble of a removed
// job ends with it.
func TestReloadOpensAndCloses(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "a/job.toml", "run = \"run.sh\"\nschedule = \"0 6 * * *\"\n")
	put(t, dir, "a/run.sh", "#!/bin/sh\n")
	put(t, dir, "b/job.toml", "run = \n")

	a := boot(t, dir)
	store := alerts.NewDBStore(a.db)
	open := func(key string) bool {
		t.Helper()
		d, err := store.Disturbance(key)
		if err != nil {
			t.Fatal(err)
		}
		return d != nil
	}
	reload := func() {
		t.Helper()
		if _, err := a.jobs.Reload(); err != nil {
			t.Fatal(err)
		}
	}

	if !open(alerts.FileKey("b")) {
		t.Fatal("broken file opened no disturbance")
	}
	job := a.jobs.Current().Jobs["a"]
	a.final(job, model.Run{Job: "a", State: model.RunFail, Started: time.Now(), Ended: time.Now()})

	put(t, dir, "b/job.toml", "run = \"run.sh\"\nschedule = \"0 6 * * *\"\n")
	put(t, dir, "b/run.sh", "#!/bin/sh\n")
	reload()
	if open(alerts.FileKey("b")) || !open("a") {
		t.Fatalf("after repair: file %v, run %v", open(alerts.FileKey("b")), open("a"))
	}

	if err := os.RemoveAll(filepath.Join(dir, "a")); err != nil {
		t.Fatal(err)
	}
	reload()
	if open("a") {
		t.Error("removed job still disturbed")
	}
}
