package web

import (
	"html"
	"net/url"
	"strings"
	"testing"
)

// A form that deletes or renews at once carries the question confirm.js
// asks first, in the reader's language and naming the thing.
func TestDestructiveFormsAsk(t *testing.T) {
	b := newBackend(t, "")
	s := b.signedIn()
	s.post("/secrets", url.Values{"name": {"SPARE"}, "value": {secretValue}}, nil)
	s.post("/access/tokens", url.Values{"name": {"andon"}, "right": {"read"}}, nil)

	cases := []struct{ page, lang, action, question string }{
		{"/secrets", "de", "/secrets/SPARE/delete", "Geheimnis „SPARE“ löschen?"},
		{"/secrets", "en", "/secrets/SPARE/delete", "Delete the secret “SPARE”?"},
		{"/access", "de", "/access/tokens/1/delete", "Token „andon“ löschen?"},
		{"/access", "en", "/access/tokens/1/delete", "Delete the token “andon”?"},
		{"/jobs/beat", "de", "/jobs/beat/renew-token", "Die alte gilt sofort nicht mehr."},
		{"/jobs/beat", "en", "/jobs/beat/renew-token", "The old one stops working at once."},
	}
	for _, c := range cases {
		w := do(b.srv, "GET", c.page, nil, s.cookies, map[string]string{"Accept-Language": c.lang})
		body := html.UnescapeString(w.Body.String())

		_, form, found := strings.Cut(body, `action="`+c.action+`"`)
		tag, _, _ := strings.Cut(form, ">")
		if !found || !strings.Contains(tag, `data-confirm="`) || !strings.Contains(tag, c.question) {
			t.Errorf("%s %s: form asks %q, want %q", c.page, c.lang, tag, c.question)
		}
		if !strings.Contains(body, `<dialog class="dialog is-danger" id="confirm"`) {
			t.Errorf("%s %s: no confirm dialog", c.page, c.lang)
		}
	}
}
