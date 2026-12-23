package web

import (
	"testing"

	"jidoka/internal/model"
	"jidoka/internal/services/status"
)

// Fail, timeout and invalid are bad; missed only warns.
func TestBadStates(t *testing.T) {
	by := map[model.JobState]int{
		model.JobFail: 1, model.JobTimeout: 2, model.JobInvalid: 4, model.JobMissed: 8,
		model.JobRunning: 16, model.JobOK: 32, model.JobPaused: 64,
	}
	want := boardCounts{Bad: 7, Missed: 8, Running: 16, OK: 32, Idle: 64}
	if got := countsOf(status.Counts{ByState: by}); got != want {
		t.Errorf("counts %+v", got)
	}

	for state, key := range map[model.JobState]string{
		model.JobFail: keyBad, model.JobTimeout: keyBad, model.JobInvalid: keyBad,
		model.JobMissed: keyWarn, model.JobOK: keyOK, model.JobRunning: keyRun, model.JobNever: keyOff,
	} {
		if got := jobKey(state); got != key {
			t.Errorf("%s: %s", state, got)
		}
	}
}
