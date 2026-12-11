package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/admiralhr99/linkgrep/internal/extract"
)

func TestWithScheme(t *testing.T) {
	for in, want := range map[string]string{
		"":                        "",
		"example.com/app.js":      "https://example.com/app.js",
		"//cdn.example.com/x.js":  "https://cdn.example.com/x.js",
		"http://a.example.com/":   "http://a.example.com/",
		" https://b.example.com ": "https://b.example.com",
	} {
		if got := withScheme(in); got != want {
			t.Errorf("withScheme(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRunList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Write([]byte(`<a href="/login">x</a><script src="app/main.js"></script>`))
		case "/app/main.js":
			w.Write([]byte(`fetch("/api/v1/users");fetch("../shared.json");x="/login"`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	list := filepath.Join(dir, "urls.txt")
	os.WriteFile(list, []byte(srv.URL+"/\n# comment\n\n"+srv.URL+"/app/main.js\n"+srv.URL+"/app/main.js\nhttp://127.0.0.1:1/dead\n"), 0o644)

	o := options{list: list, concurrency: 3, timeout: 5 * time.Second, jsonOut: true}
	var buf bytes.Buffer
	w := bufio.NewWriter(&buf)
	if code := runList(context.Background(), o, w); code != 0 {
		t.Fatalf("exit %d", code)
	}
	w.Flush()
	got := map[string]string{} // resolved -> source
	sc := bufio.NewScanner(&buf)
	for sc.Scan() {
		var l struct{ Resolved, Source string }
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			t.Fatal(err)
		}
		if _, dup := got[l.Resolved]; dup {
			t.Errorf("%s printed twice", l.Resolved)
		}
		got[l.Resolved] = l.Source
	}
	var keys []string
	for k := range got {
		keys = append(keys, strings.TrimPrefix(k, srv.URL))
	}
	sort.Strings(keys)
	if strings.Join(keys, ",") != "/api/v1/users,/app/main.js,/login,/shared.json" {
		t.Fatalf("endpoints = %v", keys)
	}
	if got[srv.URL+"/shared.json"] != srv.URL+"/app/main.js" {
		t.Errorf("../shared.json resolved against the wrong page: source %q", got[srv.URL+"/shared.json"])
	}

	// Every URL failing is an error.
	os.WriteFile(list, []byte("http://127.0.0.1:1/a\n"), 0o644)
	if code := runList(context.Background(), o, bufio.NewWriter(&bytes.Buffer{})); code != 1 {
		t.Errorf("all failed: exit %d, want 1", code)
	}
	os.WriteFile(list, []byte("# nothing\n"), 0o644)
	if code := runList(context.Background(), o, bufio.NewWriter(&bytes.Buffer{})); code != 2 {
		t.Errorf("empty list: exit %d, want 2", code)
	}
}

func TestWriterPrintsEachEndpointOnce(t *testing.T) {
	var buf bytes.Buffer
	out := bufio.NewWriter(&buf)
	w := newWriter(out, false)
	for _, l := range []struct{ v, r string }{{"/a", "https://t.com/a"}, {"https://t.com/a", ""}, {"/b", ""}, {"/b", ""}} {
		w.write(linkOf(l.v, l.r))
	}
	out.Flush()
	if buf.String() != "https://t.com/a\n/b\n" {
		t.Errorf("got %q", buf.String())
	}
}

func linkOf(v, r string) extract.Link { return extract.Link{Value: v, Resolved: r} }
