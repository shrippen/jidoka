package redact

import (
	"encoding/base64"
	"io"
	"net/url"
	"strings"
	"testing"
)

const secret = "p@ss w0rd/ü+="

func TestPlain(t *testing.T) {
	m := New([]string{secret})
	got := m.String("login " + secret + " ok")
	if got != "login *** ok" {
		t.Fatalf("got %q", got)
	}
}

func TestEncodings(t *testing.T) {
	m := New([]string{secret})
	b := []byte(secret)
	forms := map[string]string{
		"std":     base64.StdEncoding.EncodeToString(b),
		"rawstd":  base64.RawStdEncoding.EncodeToString(b),
		"url":     base64.URLEncoding.EncodeToString(b),
		"rawurl":  base64.RawURLEncoding.EncodeToString(b),
		"query":   url.QueryEscape(secret),
		"path":    url.PathEscape(secret),
		"in text": "",
	}
	delete(forms, "in text")

	for name, f := range forms {
		got := m.String("Authorization: Basic " + f + "; end")
		if strings.Contains(got, f) || !strings.Contains(got, "***") {
			t.Errorf("%s not masked: %q", name, got)
		}
	}
}

func TestShortIgnored(t *testing.T) {
	m := New([]string{"abc", "12345", ""})
	in := "abc 12345 YWJj"
	if got := m.String(in); got != in {
		t.Fatalf("got %q", got)
	}
}

func TestMinLenMasked(t *testing.T) {
	m := New([]string{"123456"})
	if got := m.String("x123456y"); got != "x***y" {
		t.Fatalf("got %q", got)
	}
}

func TestOverlap(t *testing.T) {
	m := New([]string{"secret", "secretlonger"})
	got := m.String("a secretlonger b secret c")
	if got != "a *** b *** c" {
		t.Fatalf("got %q", got)
	}
	// Order of input must not matter.
	m = New([]string{"secretlonger", "secret"})
	if got2 := m.String("secretlonger"); got2 != "***" {
		t.Fatalf("got %q", got2)
	}
}

// A secret split over any number of writes is found like in one piece, and
// nothing that could be its beginning is let out early.
func TestWriterAnySplit(t *testing.T) {
	m := New([]string{"secret", "secretlonger", "sesame-open", secret})
	text := "s se sec secret, secretlong secretlonger; sesame sesame-open" +
		base64.StdEncoding.EncodeToString([]byte(secret)) + " " + secret + secret + " ssecret\n"
	want := m.String(text)
	if strings.Contains(want, "secret,") || strings.Contains(want, secret) {
		t.Fatalf("not masked: %q", want)
	}

	for size := 1; size <= len(text); size++ {
		var out strings.Builder
		w := m.Writer(&out)
		for i := 0; i < len(text); i += size {
			if _, err := io.WriteString(w, text[i:min(i+size, len(text))]); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(want, out.String()) {
				t.Fatalf("size %d: let out %q", size, out.String())
			}
		}
		if err := w.Close(); err != nil || out.String() != want {
			t.Fatalf("size %d: %q, %v; want %q", size, out.String(), err, want)
		}
	}
}

// A text can end inside a secret: the script was killed, or a cap cut it.
func TestEndInsideSecret(t *testing.T) {
	m := New([]string{"secret", "secretlonger"})
	for in, want := range map[string]string{
		"pw=sec":          "pw=***",
		"pw=secretlong":   "pw=***",
		"pw=secret":       "pw=***",
		"these":           "these",
		"pw=secretlonger": "pw=***",
	} {
		if got := m.String(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestNilAndEmpty(t *testing.T) {
	var m *Masker
	if m.String("x") != "x" {
		t.Fatal("nil masker changed text")
	}
	if got := New(nil).String("x"); got != "x" {
		t.Fatalf("got %q", got)
	}
}

func TestHolds(t *testing.T) {
	m := New([]string{"mailpass"})
	for in, want := range map[string]bool{
		"mail": false, "": false, "x mailpass": true, "bWFpbHBhc3M=": true, "xmailpas": false,
	} {
		if got := m.Holds(in); got != want {
			t.Errorf("%q: got %t", in, got)
		}
	}
}
