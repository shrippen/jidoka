package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"jidoka/internal/crypto"
	"jidoka/internal/model"
	"jidoka/internal/repos"
	"jidoka/internal/services/alerts"
)

// Acceptance cases (LASTENHEFT.md, section 8) that need the wired server.
// QA.md lists every case with its test.

const simpleJob = "run = \"run.sh\"\nschedule = \"0 6 * * *\"\n"

// "Container-Stopp mitten im Lauf": the run ends aborted and nobody is told.
func TestStopMidRunIsSilent(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "a/job.toml", simpleJob)
	put(t, dir, "a/run.sh", "#!/bin/sh\nsleep 30\n")
	a := boot(t, dir)

	started := make(chan int64, 1)
	a.runs.OnStart(func(_ *model.Job, r model.Run) { started <- r.ID })
	if err := a.plan.RunNow("a", "test"); err != nil {
		t.Fatal(err)
	}
	id := <-started
	a.shutdown()

	r, err := repos.GetRun(a.db, id)
	if err != nil {
		t.Fatal(err)
	}
	if r.State != model.RunAborted {
		t.Errorf("state %s", r.State)
	}

	store := alerts.NewDBStore(a.db)
	if d, err := store.Disturbance("a"); d != nil || err != nil {
		t.Errorf("disturbance %+v %v", d, err)
	}
	if out, err := store.OutboxList(); len(out) != 0 || err != nil {
		t.Errorf("messages %+v %v", out, err)
	}
}

// "MASTER_KEY fehlt oder falsch": the server starts, a job with a secret
// fails before its script with a reason that names the key.
func TestStartWithBadMasterKey(t *testing.T) {
	const secret = "hunter2-hunter2"

	for name, c := range map[string]struct{ key, want string }{
		"missing": {"", "MASTER_KEY is missing."},
		"wrong":   {"another-key", "Secret TOKEN cannot be read with this MASTER_KEY."},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			put(t, dir, "a/job.toml", simpleJob+"secrets = [\"TOKEN\"]\n")
			put(t, dir, "a/run.sh", "#!/bin/sh\necho ran\n")
			put(t, dir, "b/job.toml", simpleJob)
			put(t, dir, "b/run.sh", "#!/bin/sh\necho ran\n")

			a := boot(t, dir)
			if err := a.secrets.Set("TOKEN", secret, "test"); err != nil {
				t.Fatal(err)
			}
			a.db.Close()

			// The same data, another key.
			crypto.Init(nil)
			t.Setenv(envKey, c.key)
			a, err := build()
			if err != nil {
				t.Fatal(err)
			}
			defer a.db.Close()
			if err := a.start(); err != nil {
				t.Fatal(err)
			}

			run := func(id string) model.Run {
				return a.runs.Execute(context.Background(), a.jobs.Current().Jobs[id], model.TrigManual, time.Now(), 1, "")
			}
			if r := run("a"); r.State != model.RunFail || r.Output != "" || r.Error.Text != c.want {
				t.Errorf("with secret: %s %q %q", r.State, r.Output, r.Error.Text)
			}
			if r := run("b"); r.State != model.RunOK || !strings.Contains(r.Output, "ran") {
				t.Errorf("without secret: %s %q", r.State, r.Error.Text)
			}
		})
	}
}

// "Gitea beim Start nicht erreichbar": the jobs fetched last time run on,
// the error stands on the board and opens a disturbance.
func TestStartWithoutGitea(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "a/job.toml", simpleJob)
	put(t, dir, "a/run.sh", "#!/bin/sh\n")
	t.Setenv(envData, t.TempDir())
	t.Setenv(envJobs, dir)
	t.Setenv(envKey, "")

	a, err := build()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	a.jobs.UseRepo(&fakeRepo{})
	if err := a.start(); err != nil {
		t.Fatal(err)
	}

	b, err := a.status.Board()
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Tiles) != 1 || b.Tiles[0].Job.ID != "a" {
		t.Errorf("tiles: %+v", b.Tiles)
	}
	if len(b.Invalid) != 1 || b.Invalid[0].File != model.RepoFile {
		t.Errorf("errors: %+v", b.Invalid)
	}
	if d, _ := alerts.NewDBStore(a.db).Disturbance(alerts.KeyRepo); d == nil {
		t.Error("no disturbance")
	}
}
