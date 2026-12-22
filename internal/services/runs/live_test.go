package runs

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"jidoka/internal/model"
	"jidoka/internal/repos"
)

const liveSecret = "hunter2-hunter2"

// waitLive returns the output of the only running run once it holds want.
func waitLive(t *testing.T, e env, want string) (int64, string) {
	t.Helper()

	var id int64
	var out string
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		all, err := repos.LatestRuns(e.d)
		if err != nil {
			t.Fatal(err)
		}
		id = all["demo"].ID
		if out, _ = e.svc.Live(id); strings.Contains(out, want) {
			return id, out
		}
	}
	t.Fatalf("no %q in %q", want, out)

	return 0, ""
}

// The output of a running script can be read, masked, also while only half
// of a secret has arrived; nothing of it is stored before the end.
func TestLiveMasked(t *testing.T) {
	e := setup(t)
	if err := e.sec.Set("TOKEN", liveSecret, "test"); err != nil {
		t.Fatal(err)
	}
	gate := t.TempDir() + "/go"
	j := job(t, `echo "one $TOKEN"
printf 'two hunter2-h'
while [ ! -e "`+gate+`" ]; do sleep 0.02; done
echo unter2 three
sleep 30
`)
	j.Secrets = []string{"TOKEN"}

	ctx, stop := context.WithCancel(context.Background())
	done := make(chan model.Run, 1)
	go func() { done <- e.svc.Execute(ctx, j, model.TrigManual, time.Now(), 1, "") }()

	id, half := waitLive(t, e, "two ")
	if half != "one ***\ntwo " {
		t.Errorf("half a secret: %q", half)
	}
	if r, err := repos.GetRun(e.d, id); err != nil || r.Output != "" {
		t.Errorf("stored while running: %q %v", r.Output, err)
	}

	if err := os.WriteFile(gate, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, full := waitLive(t, e, "three"); full != "one ***\ntwo *** three\n" {
		t.Errorf("whole secret: %q", full)
	}

	stop()
	if r := <-done; r.Output != "one ***\ntwo *** three\n" {
		t.Errorf("stored: %q", r.Output)
	}
	if out, ok := e.svc.Live(id); ok {
		t.Errorf("still live after the end: %q", out)
	}
}

// A character cut by the read is left out until the rest of it is there.
func TestLiveWholeCharacters(t *testing.T) {
	e := setup(t)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan model.Run, 1)
	j := job(t, `printf 'gr\303'; sleep 30`)
	go func() { done <- e.svc.Execute(ctx, j, model.TrigManual, time.Now(), 1, "") }()

	if _, out := waitLive(t, e, "gr"); out != "gr" {
		t.Errorf("%q", out)
	}
	stop()
	<-done
}

// Who hears of the end finds the run neither live nor cancellable.
func TestDoneIsNotActive(t *testing.T) {
	e := setup(t)
	e.svc.OnDone(func(_ *model.Job, r model.Run) {
		if _, live := e.svc.Live(r.ID); live || e.svc.Cancel(r.ID) {
			t.Error("still active in OnDone")
		}
	})
	e.exec(job(t, "echo hi\n"), model.TrigManual)
}
