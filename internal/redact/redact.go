// Package redact masks secret values in text (J7). It is damage control,
// not a security boundary: only the plain value and a few common
// encodings are found.
package redact

import (
	"encoding/base64"
	"io"
	"net/url"
	"sort"
	"strings"
)

const (
	// MinLen is the shortest value masked: shorter ones would mask ordinary
	// text.
	MinLen = 6
	mask   = "***"

	// minPart is the shortest beginning of a secret masked at the end of a
	// text: a killed script or a cut text can stop inside a secret.
	minPart = 3
)

// Masker replaces secrets and their encoded forms.
type Masker struct {
	// forms lists what to hide by its first byte, longest first.
	forms map[byte][]string
}

// New builds a Masker. Values shorter than MinLen bytes are ignored.
func New(values []string) *Masker {
	seen := map[string]bool{}
	m := &Masker{forms: map[byte][]string{}}

	add := func(f string) {
		if len(f) < MinLen || seen[f] {
			return
		}
		seen[f] = true
		m.forms[f[0]] = append(m.forms[f[0]], f)
	}

	for _, v := range values {
		if len(v) < MinLen {
			continue
		}
		b := []byte(v)
		add(v)
		add(base64.StdEncoding.EncodeToString(b))
		add(base64.RawStdEncoding.EncodeToString(b))
		add(base64.URLEncoding.EncodeToString(b))
		add(base64.RawURLEncoding.EncodeToString(b))
		add(url.QueryEscape(v))
		add(url.PathEscape(v))
	}

	// Longest first, so a long form wins over a prefix of it.
	for _, forms := range m.forms {
		sort.SliceStable(forms, func(i, j int) bool { return len(forms[i]) > len(forms[j]) })
	}
	return m
}

// String returns s with every known secret form replaced by ***.
func (m *Masker) String(s string) string {
	if m == nil || len(m.forms) == 0 {
		return s
	}

	var out strings.Builder
	w := m.Writer(&out)
	_, _ = io.WriteString(w, s)
	_ = w.Close()
	return out.String()
}

// Holds reports whether a whole secret form is in s. Unlike String it lets
// the mere beginning of one pass: "mail" does not hold "mailpass".
func (m *Masker) Holds(s string) bool {
	text := []byte(s)
	for i := range text {
		if n, _ := m.match(text[i:]); n > 0 {
			return true
		}
	}
	return false
}

// match finds the secret form text begins with. begun reports that text ends
// inside a form: more of it may follow.
func (m *Masker) match(text []byte) (length int, begun bool) {
	for _, f := range m.forms[text[0]] {
		if len(text) < len(f) {
			begun = begun || strings.HasPrefix(f, string(text))
			continue
		}
		if string(text[:len(f)]) == f {
			return len(f), begun
		}
	}
	return 0, begun
}

// Writer masks a stream. A secret may arrive in pieces, so the writer holds
// back an end that could be the beginning of one until it knows more:
//
//	Write("pw=hunt") -> "pw="     Write("er2!") -> "***!"
type Writer struct {
	m    *Masker
	to   io.Writer
	held []byte
}

// Writer returns a masking writer in front of to. Close writes what is held.
func (m *Masker) Writer(to io.Writer) *Writer {
	return &Writer{m: m, to: to}
}

// Write masks p; it reports p as written although an end may be held back.
func (w *Writer) Write(p []byte) (int, error) {
	if w.m == nil {
		return w.to.Write(p)
	}

	text := append(w.held, p...)
	out, rest := w.m.scan(text)
	w.held = append([]byte(nil), rest...)

	if len(out) == 0 {
		return len(p), nil
	}
	if _, err := w.to.Write(out); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Close ends the stream: a held beginning of a secret is masked too, unless
// it is too short to tell from ordinary text.
func (w *Writer) Close() error {
	var out []byte
	for len(w.held) > 0 {
		n, begun := w.m.match(w.held)
		switch {
		case begun && len(w.held) >= minPart:
			out, w.held = append(out, mask...), nil
		case n > 0:
			out, w.held = append(out, mask...), w.held[n:]
		default:
			out, w.held = append(out, w.held[0]), w.held[1:]
		}
	}

	if len(out) == 0 {
		return nil
	}
	_, err := w.to.Write(out)
	return err
}

// scan masks text up to the first place where a secret has begun but not
// ended; rest starts there.
func (m *Masker) scan(text []byte) (out, rest []byte) {
	out = make([]byte, 0, len(text))
	for i := 0; i < len(text); {
		n, begun := m.match(text[i:])
		switch {
		case begun:
			return out, text[i:]
		case n > 0:
			out = append(out, mask...)
			i += n
		default:
			out = append(out, text[i])
			i++
		}
	}
	return out, nil
}
