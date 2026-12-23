package web

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"jidoka/internal/crypto"
	"jidoka/internal/repos"
	"jidoka/internal/services/secrets"
)

// upload posts doc like the import form of the settings page.
func (s signed) upload(csrf, doc string) *httptest.ResponseRecorder {
	s.b.t.Helper()

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err := form.WriteField(csrfField, csrf); err != nil {
		s.b.t.Fatal(err)
	}
	file, err := form.CreateFormFile(fieldFile, exportName)
	if err != nil {
		s.b.t.Fatal(err)
	}
	if _, err := file.Write([]byte(doc)); err != nil {
		s.b.t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		s.b.t.Fatal(err)
	}

	r := httptest.NewRequest("POST", importPath, &body)
	r.Header.Set("Content-Type", form.FormDataContentType())
	for _, c := range s.cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	s.b.srv.Handler().ServeHTTP(w, r)

	return w
}

// The file goes out without a secret, comes back in, and the page then
// names the secrets still to set.
func TestExportImport(t *testing.T) {
	b := newBackend(t, "")
	s := b.signedIn()
	if err := b.secrets.Set(secrets.AppriseKey, "hunter2-key", "test"); err != nil {
		t.Fatal(err)
	}
	if w := s.post(settingsPath, settingsForm("max_parallel", "4", "apprise_url", "http://a/notify"), nil); w.Code != http.StatusSeeOther {
		t.Fatalf("save: %d", w.Code)
	}

	w := s.get(exportPath)
	doc := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Disposition"), exportName) || w.Header().Get("Cache-Control") != noStoreCache {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	if !strings.Contains(doc, "max_parallel: 4") || strings.Contains(doc, "hunter2") {
		t.Errorf("export:\n%s", doc)
	}

	if err := b.secrets.Delete(secrets.AppriseKey, "test"); err != nil {
		t.Fatal(err)
	}
	w = s.upload(s.csrf, strings.Replace(doc, "max_parallel: 4", "max_parallel: 7", 1))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/settings?imported=1&unset=APPRISE_KEY" {
		t.Fatalf("%d %s", w.Code, w.Header())
	}
	if got := b.jobs.Current().Settings.MaxParallel; got != 7 {
		t.Errorf("in force: %d", got)
	}

	body := s.get(w.Header().Get("Location") + "&unset=FOREIGN").Body.String()
	if !strings.Contains(body, "callout-ok") || !strings.Contains(body, `href="/secrets?name=APPRISE_KEY#new"`) || strings.Contains(body, "FOREIGN") {
		t.Errorf("page: %s", body)
	}
}

// A refused file changes nothing, and no page or log repeats its values.
func TestImportError(t *testing.T) {
	b := newBackend(t, "")
	s := b.signedIn()

	for _, doc := range []string{
		"settings:\n  zone: UTC\n  smtp_password: hunter2-pw\n",
		"settings:\n  channels:\n    apprise:\n      url: http://me:hunter2-pw@a/notify\n",
	} {
		w := s.upload(s.csrf, doc)
		body := w.Body.String()
		if w.Code != http.StatusBadRequest || !strings.Contains(body, "Nicht importiert") || strings.Contains(body, "hunter2") {
			t.Errorf("%d %s", w.Code, body)
		}
	}
	if w := s.upload("wrong", "settings: {}\n"); w.Code != http.StatusForbidden {
		t.Errorf("without csrf: %d", w.Code)
	}
	if w := s.post(importPath, nil, nil); w.Code != http.StatusBadRequest {
		t.Errorf("without file: %d", w.Code)
	}

	if _, ok, err := repos.GetSettings(b.db); ok || err != nil {
		t.Errorf("stored: %v %v", ok, err)
	}
}

func TestExportNeedsLogin(t *testing.T) {
	e := newEnv(t)
	if w := do(e.srv, "GET", exportPath, nil, nil, nil); w.Code != http.StatusSeeOther {
		t.Errorf("%d", w.Code)
	}
}

// A form that cannot be read whole is refused, not stored in part.
func TestBrokenFormRefused(t *testing.T) {
	b := newBackend(t, "")
	s := b.signedIn()

	r := httptest.NewRequest("POST", settingsPath, strings.NewReader(csrfField+"="+s.csrf+"&zone=UTC&smtp=%zz"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range s.cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	b.srv.Handler().ServeHTTP(w, r)

	if w.Code != http.StatusForbidden {
		t.Errorf("%d", w.Code)
	}
}

// With another master key the export says so, instead of "internal error".
func TestExportWrongKey(t *testing.T) {
	b := newBackend(t, "")
	s := b.signedIn()
	if err := b.secrets.Set(secrets.AppriseKey, "hunter2-key", "test"); err != nil {
		t.Fatal(err)
	}
	crypto.Init(crypto.Derive("another-key", []byte("test-salt-0123456789")))

	w := s.get(exportPath)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "mit diesem MASTER_KEY nicht lesen") {
		t.Errorf("%d", w.Code)
	}
}
