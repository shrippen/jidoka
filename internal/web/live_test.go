package web

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

const pollMark = `hx-trigger="every 5s"`

// A run page and a job page poll while something runs, and stop after it.
func TestLivePages(t *testing.T) {
	b := newBackend(t, "")
	b.job("slow", "sleep 30\n", "")
	if err := b.jobs.Load(); err != nil {
		t.Fatal(err)
	}
	b.plan.Apply(b.jobs.Current())
	s := b.signedIn()

	polls := func(path string, want bool) {
		t.Helper()
		w := s.get(path)
		if w.Code != http.StatusOK || strings.Contains(w.Body.String(), pollMark) != want {
			t.Errorf("%s: %d, polls %v, want %v", path, w.Code, !want, want)
		}
	}

	// Right after "run now" the job is busy, its run maybe not stored yet.
	if w := s.post("/jobs/slow/run", nil, nil); w.Code != http.StatusSeeOther {
		t.Fatalf("run: %d", w.Code)
	}
	polls("/jobs/slow", true)
	polls("/jobs/slow/live", true)
	polls("/jobs/slow?before=1000", false)

	var id int64
	for i := 0; i < 500 && id == 0; i++ {
		id = b.lastID("slow")
		time.Sleep(10 * time.Millisecond)
	}
	run := "/runs/" + itoa(id)
	polls(run, true)
	polls(run+"/live", true)
	if body := s.get(run + "/live").Body.String(); strings.Contains(body, "<html") {
		t.Error("the run fragment carries the frame")
	}

	// The row exists a moment before the run can be cancelled.
	for i := 0; i < 100 && s.post(run+"/cancel", nil, nil).Code == http.StatusConflict; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	b.waitDone("slow", 0)
	waitIdle(t, b.plan, "slow")

	for _, path := range []string{run, run + "/live", "/jobs/slow", "/jobs/slow/live"} {
		polls(path, false)
	}
}

func TestLiveNeedsLogin(t *testing.T) {
	e := newEnv(t)
	for _, path := range []string{"/jobs/hello/live", "/runs/1/live"} {
		w := do(e.srv, "GET", path, nil, nil, nil)
		if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), loginPath) {
			t.Errorf("%s: %d %s", path, w.Code, w.Header().Get("Location"))
		}
		w = do(e.srv, "GET", path, nil, nil, map[string]string{hxRequest: "true"})
		if !strings.HasPrefix(w.Header().Get(hxRedirect), loginPath) {
			t.Errorf("%s by htmx: %v", path, w.Header())
		}
	}
}
