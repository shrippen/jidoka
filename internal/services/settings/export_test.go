package settings

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"jidoka/internal/conf"
	"jidoka/internal/crypto"
	"jidoka/internal/repos"
	"jidoka/internal/services/secrets"
)

// fullForm sets every field, none with access data.
func fullForm(f Form) Form {
	f.Zone, f.Locale, f.QuietFrom, f.QuietTo = "UTC", "en", "22:00", "07:00"
	f.Heartbeat, f.MaxParallel, f.KeepRuns, f.Keep = "5m", "4", "90", "30d"
	f.AndonURL, f.BaseURL = "https://andon.example.org", "https://jidoka.example.org/sub"
	f.AppriseURL, f.Tags = "http://apprise:8000/notify", []TagRow{{Name: "handy", Tag: "phone"}}
	f.SMTP, f.Security, f.User, f.From, f.ToList = "smtp.example.org:465", "tls", "mailer", "j@example.org", "a@example.org\nb@example.org"

	return f
}

func (r *rig) mustSave(f Form) {
	r.t.Helper()
	if errs := r.save(f); len(errs) > 0 {
		r.t.Fatal(errs)
	}
}

func (r *rig) export() string {
	r.t.Helper()

	doc, err := r.svc.Export()
	if err != nil {
		r.t.Fatal(err)
	}

	return string(doc)
}

func (r *rig) load(doc string) Imported {
	r.t.Helper()

	res, err := r.svc.Import([]byte(doc), "tester")
	if err != nil {
		r.t.Fatal(err)
	}

	return res
}

// An export read into an empty database leaves the same document, and says
// which secrets are still to set.
func TestExportRoundTrip(t *testing.T) {
	a := newRig(t)
	a.mustSave(fullForm(a.form()))
	profiles := append(standardOnly(t, a), ProfileForm{Name: "leise", Rules: []RuleForm{{
		On: []string{"success"}, Channels: []string{"apprise:handy", "mail"}, To: "x@example.org",
		Tail: "0", Digest: "weekly Mon 08:00", Attach: true,
	}}})
	if errs, err := a.svc.SaveProfiles(profiles, "tester"); err != nil || len(errs) > 0 {
		t.Fatal(errs, err)
	}
	for _, name := range []string{secrets.SMTPPassword, secrets.AndonHookURL} {
		if err := a.sec.Set(name, "value-of-"+name, "tester"); err != nil {
			t.Fatal(err)
		}
	}

	doc := a.export()
	b := newRig(t)
	res := b.load(doc)
	if len(res.Errors) > 0 {
		t.Fatalf("%v\n%s", res.Errors, doc)
	}
	if b.stored() != a.stored() {
		t.Errorf("got\n%s\nwant\n%s", b.stored(), a.stored())
	}

	want := []string{secrets.AppriseKey, secrets.SMTPPassword, secrets.HeartbeatURL, secrets.AndonHookURL}
	if !slices.Equal(res.Unset, want) {
		t.Errorf("unset %v, want %v", res.Unset, want)
	}
	if got := b.jobs.Current().Settings.MaxParallel; got != 4 {
		t.Errorf("in force: %d", got)
	}
	if l, err := repos.RecentAudit(b.db, 1); err != nil || len(l) != 1 || l[0].Target != auditImport {
		t.Errorf("audit %v %v", l, err)
	}
}

func standardOnly(t *testing.T, r *rig) []ProfileForm {
	t.Helper()

	v, err := r.svc.Profiles()
	if err != nil {
		t.Fatal(err)
	}

	return v.Profiles
}

// Access data in any field stays out of the file, which names the field.
func TestExportHoldsNoSecret(t *testing.T) {
	const stored = "hunter2-hunter2"

	for name, c := range map[string]struct {
		edit   func(*Form)
		secret string
		field  string
	}{
		"userinfo":       {func(f *Form) { f.AppriseURL = "http://me:pw-in-url@apprise/notify" }, "pw-in-url", "channels.apprise.url"},
		"query":          {func(f *Form) { f.AndonURL = "https://andon/?token=q-token" }, "q-token", "andon_url"},
		"fragment":       {func(f *Form) { f.BaseURL = "https://jidoka/#f-token" }, "f-token", "base_url"},
		"apprise key":    {func(f *Form) { f.AppriseURL = "http://apprise/notify/key-in-path" }, "key-in-path", "channels.apprise.url"},
		"smtp login":     {func(f *Form) { f.SMTP = "me:pw-in-host@smtp:587" }, "pw-in-host", "channels.mail.smtp"},
		"stored in path": {func(f *Form) { f.AndonURL = "https://andon/" + stored }, stored, "andon_url"},
		"stored in tag":  {func(f *Form) { f.Tags = []TagRow{{"handy", stored}} }, stored, "channels.apprise.tags"},
		"stored as user": {func(f *Form) { f.User = stored }, stored, "channels.mail.user"},
		"stored as from": {func(f *Form) { f.From = stored + "@x" }, stored, "channels.mail.from"},
		"stored in to":   {func(f *Form) { f.ToList = "a@x\n" + stored + "@x" }, stored, "channels.mail.to"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			if err := r.sec.Set("JOB_TOKEN", stored, "tester"); err != nil {
				t.Fatal(err)
			}
			f := fullForm(r.form())
			c.edit(&f)
			r.mustSave(f)
			before := r.stored()

			doc := r.export()
			if strings.Contains(doc, c.secret) || !strings.Contains(doc, "- "+c.field+"\n") {
				t.Errorf("want %s left out:\n%s", c.field, doc)
			}

			// Here the value is known, so the way back changes nothing.
			if res := r.load(doc); len(res.Errors) > 0 || r.stored() != before {
				t.Errorf("back: %v\n%s", res.Errors, r.stored())
			}

			// Elsewhere it is missing: said at the field, nothing stored.
			other := newRig(t)
			if _, ok := other.load(doc).Errors[c.field]; !ok || other.stored() != "" {
				t.Errorf("no error at %s, stored %q", c.field, other.stored())
			}
		})
	}
}

// A secret in a profile cannot be left out: no file at all.
func TestExportRefused(t *testing.T) {
	r := newRig(t)
	if err := r.sec.Set("JOB_TOKEN", `quote"inside`, "tester"); err != nil {
		t.Fatal(err)
	}
	ps := standardOnly(t, r)
	ps[0].Rules[0].Channels = []string{"mail"}
	ps[0].Rules[0].To = `quote"inside@example.org`
	if errs, err := r.svc.SaveProfiles(ps, "tester"); err != nil || len(errs) > 0 {
		t.Fatal(errs, err)
	}

	if doc, err := r.svc.Export(); !errors.Is(err, ErrHoldsSecret) || doc != nil {
		t.Errorf("%v\n%s", err, doc)
	}

	// Secrets that cannot be read cannot be looked for.
	crypto.Init(nil)
	if doc, err := r.svc.Export(); !errors.Is(err, crypto.ErrMissingKey) || doc != nil {
		t.Errorf("without key: %v\n%s", err, doc)
	}
}

// The beginning of a secret is no secret: an address on the same host as
// the hook, or the word "mail" beside a secret "mailpass-2024".
func TestExportKeepsBeginnings(t *testing.T) {
	r := newRig(t)
	r.mustSave(fullForm(r.form()))
	for name, value := range map[string]string{
		secrets.AndonHookURL: "https://andon.example.org/hooks/1/abcdef",
		"JOB_TOKEN":          "mailpass-2024",
	} {
		if err := r.sec.Set(name, value, "tester"); err != nil {
			t.Fatal(err)
		}
	}

	doc := r.export()
	if strings.Contains(doc, "left_out") || !strings.Contains(doc, "andon_url: https://andon.example.org") {
		t.Errorf("got\n%s", doc)
	}
}

// A stored document that does not load is not exported as the defaults.
func TestExportBroken(t *testing.T) {
	r := newRig(t)
	if err := repos.PutSettings(r.db, "zone = ["); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Export(); !errors.Is(err, ErrBroken) {
		t.Error(err)
	}
}

// A bad file stores nothing and names the place. What cannot be read, or
// has an unknown key, is not repeated; a refused value is, as in the form.
func TestImportRefused(t *testing.T) {
	const standard = "  profiles:\n    standard:\n      - on: [fail]\n        channels: [mail]\n"

	for name, c := range map[string]struct{ doc, field, says string }{
		"empty":        {"", "file", "YAML"},
		"no yaml":      {"settings: [hunter2", "file", "ine"},
		"unknown key":  {"settings:\n  smtp_password: hunter2\n" + standard, "file", `Line 2: unknown key "smtp_password"`},
		"wrong type":   {"settings:\n  keep_runs: hunter2\n" + standard, "file", "Line 2"},
		"bad zone":     {"settings:\n  zone: Mars/Base\n" + standard, "zone", "Mars/Base"},
		"negative":     {"settings:\n  profiles:\n    standard:\n      - on: [fail]\n        channels: [mail]\n        after: -3\n", "profiles.standard.0.after", "negative"},
		"two parts":    {"settings:\n" + standard + "---\nsecret: hunter2\n", "file", "YAML"},
		"no standard":  {"settings:\n  zone: UTC\n", "profiles.standard", "required"},
		"profile name": {"settings:\n" + standard + "    \"a b\":\n      - on: [fail]\n        channels: [mail]\n", "profiles.a b.name", "letters"},
		"no rule":      {"settings:\n" + standard + "    leer: []\n", "profiles.leer.rules", ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			res := r.load(c.doc)

			le, ok := res.Errors[c.field]
			if !ok || !strings.Contains(le.Msg, c.says) || strings.Contains(le.Msg, "hunter2") {
				t.Errorf("%v", res.Errors)
			}
			if r.stored() != "" {
				t.Errorf("stored %s", r.stored())
			}
		})
	}
}

// A profile a job names cannot vanish by an import.
func TestImportKeepsUsedProfile(t *testing.T) {
	r := newRig(t)
	doc := r.export()

	ps := append(standardOnly(t, r), ProfileForm{Name: "leise", Rules: []RuleForm{{On: []string{"fail"}, Channels: []string{"mail"}}}})
	if errs, err := r.svc.SaveProfiles(ps, "tester"); err != nil || len(errs) > 0 {
		t.Fatal(errs, err)
	}
	r.job("a", "notify_profile = \"leise\"\n")
	if err := r.jobs.Load(); err != nil {
		t.Fatal(err)
	}

	if _, ok := r.load(doc).Errors[usedField("leise")]; !ok || !strings.Contains(r.stored(), "leise") {
		t.Errorf("profile gone: %s", r.stored())
	}
}

// Each open field reads and clears its own value, so none stays in the
// file by a mix-up.
func TestExportFieldsKnown(t *testing.T) {
	r := newRig(t)
	r.mustSave(fullForm(r.form()))
	d, lerr := conf.ParseDraft([]byte(r.stored()))
	if lerr != nil {
		t.Fatal(lerr)
	}

	for _, f := range openFields() {
		if !filled(f, d) {
			t.Errorf("%s reads nothing", f.name)
		}
		f.take(&d, conf.Draft{})
		if filled(f, d) {
			t.Errorf("%s is not cleared", f.name)
		}
	}
}
