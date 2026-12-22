package alerts

import (
	"strings"
	"testing"
	"time"

	"jidoka/internal/i18n"
	"jidoka/internal/model"
)

// TestRunErrorFollowsLocale: Jidoka's own reason reads in the language of
// messages, whatever language the pages use.
func TestRunErrorFollowsLocale(t *testing.T) {
	for locale, want := range map[string]string{
		"en": "Secret missing: TOKEN",
		"de": "Geheimnis fehlt: TOKEN",
	} {
		h := newHarness(t)
		h.set.Settings.Locale = locale
		h.done(h.job("a", nil), model.RunFail, h.now.Add(-time.Minute), AttemptFinal, func(r *model.Run) {
			r.Error = i18n.RunError(i18n.RunErrSecret, "TOKEN")
		})
		h.tick()

		h.wantApprise(1)
		if body := h.apprises[0].msg.Body; !strings.Contains(body, want) {
			t.Errorf("locale %q: body %q lacks %q", locale, body, want)
		}
	}
}

// An item with a Note that reaches a digest (an older outbox row) keeps its
// own word there.
func TestDigestShowsNote(t *testing.T) {
	h := newHarness(t)
	it := item{Name: "Job a", Event: model.EvRecover, Note: noteFileFixed, At: h.now, Zone: "UTC"}

	r := h.eng.renderDigest(texts["de"], "de", []item{it})
	if !strings.Contains(r.Body, "Job a: Datei wieder gültig") {
		t.Errorf("body %q", r.Body)
	}
}
