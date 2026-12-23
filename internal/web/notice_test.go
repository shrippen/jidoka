package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"jidoka/internal/repos"
	"jidoka/internal/services/secrets"
)

const (
	sentText   = "Testnachricht gesendet"
	failedText = "Testnachricht fehlgeschlagen"
)

// apprised is a backend whose standard profile sends to an Apprise server
// that answers with status.
func apprised(t *testing.T, status int) (*backend, signed) {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)

	b := newBackend(t, "")
	err := repos.PutSettings(b.db, "[channels.apprise]\nurl = \""+srv.URL+"\"\n\n"+
		"[[profiles.standard]]\non = [\"fail\"]\nchannels = [\"apprise\"]\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.secrets.Set(secrets.AppriseKey, "key", "test"); err != nil {
		t.Fatal(err)
	}
	if err := b.jobs.Load(); err != nil {
		t.Fatal(err)
	}
	return b, b.signedIn()
}

// The result of a test message shows once, on the page the action leads to,
// and only to who sent it.
func TestTestMessageNotice(t *testing.T) {
	cases := []struct {
		name, action, target, want string
		status                     int
	}{
		{"channel fails", "/channels/apprise/test", "/channels", failedText, http.StatusBadGateway},
		{"rule fails", "/jobs/hello/rules/0/test", "/jobs/hello", failedText, http.StatusBadGateway},
		{"unknown rule", "/jobs/hello/rules/9/test", "/jobs/hello", failedText, http.StatusOK},
		{"channel sends", "/channels/apprise/test", "/channels", sentText, http.StatusOK},
		{"rule sends", "/jobs/hello/rules/0/test", "/jobs/hello", sentText, http.StatusOK},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b, s := apprised(t, c.status)
			other := b.signedIn()

			w := s.post(c.action, nil, nil)
			if w.Code != http.StatusSeeOther || w.Header().Get("Location") != c.target {
				t.Fatalf("%d %s", w.Code, w.Header().Get("Location"))
			}

			if body := other.get(c.target).Body.String(); strings.Contains(body, c.want) {
				t.Errorf("another session sees the notice")
			}
			if body := s.get(c.target).Body.String(); !strings.Contains(body, c.want) {
				t.Errorf("notice %q missing", c.want)
			}
			if body := s.get(c.target).Body.String(); strings.Contains(body, c.want) {
				t.Errorf("notice shown twice")
			}
		})
	}
}

// A notice nobody reads is dropped: the map does not grow with old sessions.
func TestNoticeExpires(t *testing.T) {
	n := newNotices()
	now := time.Now()
	n.put("old", nil, now)
	n.put("new", nil, now.Add(noticeLife+time.Second))

	if len(n.byToken) != 1 {
		t.Errorf("%d notices kept, want 1", len(n.byToken))
	}
	if n.take("new", now.Add(3*noticeLife)) != nil {
		t.Error("an expired notice was shown")
	}
}

// Errors of two channels stay apart on the page.
func TestNoticeSeparatesErrors(t *testing.T) {
	n, now := newNotices(), time.Now()
	n.put("s", errors.Join(errors.New("apprise: down"), errors.New("mail: down")), now)

	if got := n.take("s", now).Reason; got != "apprise: down; mail: down" {
		t.Errorf("reason %q", got)
	}
}
