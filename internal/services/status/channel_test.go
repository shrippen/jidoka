package status

import (
	"context"
	"errors"
	"testing"
	"time"

	"jidoka/internal/drivers/apprise"
	"jidoka/internal/model"
	"jidoka/internal/services/alerts"
	"jidoka/internal/services/secrets"
)

// "Apprise nicht erreichbar": after three tries the board names the channel
// as down. The switch to mail is TestAppriseDownFallsBackToMail.
func TestBoardShowsDownChannel(t *testing.T) {
	e := newEnv(t)
	e.settings("[channels.apprise]\nurl = \"http://apprise/notify\"\n" +
		"[[profiles.standard]]\non = [\"fail\"]\nchannels = [\"apprise\"]\n")
	e.job("a", "")
	e.start()

	eng := alerts.New(alerts.Config{
		Store: alerts.NewDBStore(e.d), Set: e.jobs.Current, Now: e.clk.Now,
		Secrets: func(...string) (map[string]string, error) { return map[string]string{secrets.AppriseKey: "key"}, nil },
		Apprise: func(context.Context, string, string, string, apprise.Msg) error { return errors.New("refused") },
	})
	e.svc = New(Deps{DB: e.d, Jobs: e.jobs, Plan: e.plan, Watch: e.w, Alerts: eng, Secrets: e.sec, Now: e.clk.Now})

	job, _ := e.jobs.Job("a")
	if err := eng.RunDone(job, model.Run{Job: "a", State: model.RunFail, Slot: e.clk.Now(), Ended: e.clk.Now()}); err != nil {
		t.Fatal(err)
	}
	for _, wait := range []time.Duration{0, time.Minute, 5 * time.Minute} {
		e.clk.Set(e.clk.Now().Add(wait))
		if err := eng.Tick(context.Background(), e.clk.Now()); err != nil {
			t.Fatal(err)
		}
	}

	b, err := e.svc.Board()
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Channels) != 1 || b.Channels[0].Channel != alerts.ChanApprise || b.Channels[0].LastError == "" {
		t.Errorf("channels: %+v", b.Channels)
	}
}
