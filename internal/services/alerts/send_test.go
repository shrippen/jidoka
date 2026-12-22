package alerts

import (
	"context"
	"errors"
	"strings"
	"testing"

	"jidoka/internal/redact"
)

// A server may answer with the key or password it got; the stored and shown
// error must not hold it.
func TestSendErrorMasked(t *testing.T) {
	h := newHarness(t)
	h.eng.cfg.Mask = redact.New([]string{"key-of-apprise"}).String
	h.appriseErr = errors.New("apprise: 400: no config for key-of-apprise")

	err := h.eng.TestChannel(context.Background(), ChanApprise)
	if err == nil || strings.Contains(err.Error(), "key-of-apprise") {
		t.Errorf("returned: %v", err)
	}
	if got := h.store.deliv; len(got) != 1 || got[0].Error != "apprise: 400: no config for ***" {
		t.Errorf("stored: %+v", got)
	}
}
