package apprise

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestSendPostsJSON(t *testing.T) {
	var path, ctype string
	var got map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, ctype = r.URL.Path, r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
	}))
	defer srv.Close()

	err := Send(context.Background(), srv.URL+"/notify/", "k3y", "handy",
		Msg{Title: "T", Body: "B", Type: TypeFailure, Format: FormatMarkdown})
	if err != nil {
		t.Fatal(err)
	}

	if path != "/notify/k3y" || ctype != "application/json" {
		t.Fatalf("path=%q ctype=%q", path, ctype)
	}
	want := map[string]string{"title": "T", "body": "B", "type": "failure", "tag": "handy", "format": "markdown"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

func TestSendDefaultsAndNoTag(t *testing.T) {
	var got map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
	}))
	defer srv.Close()

	if err := Send(context.Background(), srv.URL, "k", "", Msg{Body: "B"}); err != nil {
		t.Fatal(err)
	}
	if _, has := got["tag"]; has || got["type"] != "info" || got["format"] != "text" {
		t.Fatalf("got %v", got)
	}
}

func TestSendErrorHidesKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusBadRequest)
	}))
	url := srv.URL
	err := Send(context.Background(), url, "secretkey", "", Msg{})
	if err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("err = %v", err)
	}

	srv.Close()
	err = Send(context.Background(), url, "secretkey", "", Msg{})
	if err == nil || strings.Contains(err.Error(), "secretkey") {
		t.Fatalf("key leaked or no error: %v", err)
	}
}

// The address a redirect leads to does not learn the URL with the key. Go
// sends it as Referer unless the way leads from https to http.
func TestRedirectHidesKey(t *testing.T) {
	const key = "k3y-secret"
	var seen http.Header
	target := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = r.Header.Clone()
	}))
	t.Cleanup(target.Close)

	// localhost and 127.0.0.1 are two hosts to Go.
	other := strings.Replace(target.URL, "127.0.0.1", "localhost", 1)
	to := func(url string) http.Handler {
		return http.RedirectHandler(url, http.StatusTemporaryRedirect)
	}
	first := httptest.NewServer(to(other))
	t.Cleanup(first.Close)

	same := http.NewServeMux()
	same.Handle("/"+key, to("/moved"))
	same.HandleFunc("/moved", func(_ http.ResponseWriter, r *http.Request) { seen = r.Header.Clone() })
	sameHost := httptest.NewServer(same)
	t.Cleanup(sameHost.Close)

	secure := httptest.NewTLSServer(to(other))
	t.Cleanup(secure.Close)
	old := http.DefaultTransport
	http.DefaultTransport = secure.Client().Transport
	t.Cleanup(func() { http.DefaultTransport = old })

	for name, url := range map[string]string{
		"same host": sameHost.URL, "other host": first.URL, "https to http": secure.URL,
	} {
		t.Run(name, func(t *testing.T) {
			seen = nil
			if err := Send(context.Background(), url, key, "", Msg{Title: "t"}); err != nil {
				t.Fatal(err)
			}
			if seen == nil {
				t.Fatal("target not called")
			}
			if ref := seen.Get("Referer"); ref != "" {
				t.Errorf("Referer = %q", ref)
			}
		})
	}
}

// A server that redirects forever is given up, and the error hides the key.
func TestRedirectLoop(t *testing.T) {
	const key = "k3y-secret"
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		http.Redirect(w, r, r.URL.String(), http.StatusTemporaryRedirect)
	}))
	t.Cleanup(srv.Close)

	err := Send(context.Background(), srv.URL, key, "", Msg{Title: "t"})
	if err == nil || strings.Contains(err.Error(), key) || hits != 10 {
		t.Fatalf("err = %v after %d calls", err, hits)
	}
}

// On 301, 302 and 303 Go turns the POST into a GET without content. That
// is no delivery, even if the target, like a login page, answers 200.
func TestRedirectLosesMessage(t *testing.T) {
	const key = "k3y+s/x"
	for _, status := range []int{
		http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect,
	} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			got := ""
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/login" {
					// A login page is told where to go back to.
					http.Redirect(w, r, "/login?rd="+url.QueryEscape(r.URL.String()), status)
					return
				}
				raw, _ := io.ReadAll(r.Body)
				got = string(raw)
			}))
			t.Cleanup(srv.Close)

			err := Send(context.Background(), srv.URL, key, "", Msg{Title: "t"})
			if keeps := status >= http.StatusTemporaryRedirect; keeps != (err == nil) || keeps != (got != "") {
				t.Fatalf("err = %v, body = %q", err, got)
			}
			if err != nil && err.Error() != "apprise: a redirect lost the message" {
				t.Errorf("err = %v", err)
			}
		})
	}
}
