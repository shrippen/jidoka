package conf

import (
	"testing"

	"jidoka/internal/model"
)

// M3, M4: own rules replace the profile; an empty list means none; no job
// or no profile name means "standard". after counts for fail and timeout only.
func TestRulesOf(t *testing.T) {
	std := []model.Rule{{After: 3, On: []model.Event{model.EvFail}}}
	loud := []model.Rule{{}, {}}
	set := model.Set{Settings: model.Settings{Profiles: map[string][]model.Rule{"standard": std, "loud": loud}}}

	for name, c := range map[string]struct {
		job  *model.Job
		want int
	}{
		"nil job": {nil, 1},
		"unnamed": {&model.Job{}, 1},
		"named":   {&model.Job{Profile: "loud"}, 2},
		"own":     {&model.Job{Profile: "loud", Rules: []model.Rule{{}, {}, {}}}, 3},
		"none":    {&model.Job{Rules: []model.Rule{}}, 0},
	} {
		if got, _ := RulesOf(set.Settings, c.job); len(got) != c.want {
			t.Errorf("%s: %d rules, want %d", name, len(got), c.want)
		}
	}

	r := std[0]
	if !r.Hears(model.EvFail) || r.Hears(model.EvMissed) {
		t.Error("events")
	}
	if r.Threshold(model.EvTimeout) != 3 || r.Threshold(model.EvMissed) != 1 || (model.Rule{}).Threshold(model.EvFail) != 1 {
		t.Error("threshold")
	}
}
