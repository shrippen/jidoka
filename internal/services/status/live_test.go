package status

import (
	"testing"
	"time"

	"jidoka/internal/model"
	"jidoka/internal/repos"
)

// endsNow is a run that ends the moment someone asks for its output.
type endsNow struct {
	e  *env
	id int64
}

func (l endsNow) Live(int64) (string, bool) {
	r := model.Run{ID: l.id, State: model.RunOK, Ended: time.Now().UTC(), Output: "done"}
	if err := repos.FinishRun(l.e.d, r); err != nil {
		l.e.t.Fatal(err)
	}
	return "", false
}

// A run that ends while its page is read never shows as running without
// output: the page would lose the text it had a moment ago.
func TestRunEndsWhileRead(t *testing.T) {
	e := newEnv(t)
	id := e.run("a", model.RunRunning, time.Minute, time.Time{}, "")
	e.svc = New(Deps{DB: e.d, Jobs: e.jobs, Runs: endsNow{e, id}, Now: e.clk.Now})

	p, err := e.svc.Run(id)
	if err != nil {
		t.Fatal(err)
	}
	if p.Run.State != model.RunOK || p.Run.Output != "done" {
		t.Errorf("state %s, output %q", p.Run.State, p.Run.Output)
	}
}
