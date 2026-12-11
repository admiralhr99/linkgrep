package extract

import (
	"strings"
	"testing"
)

const sample = "var a = \"/api/v1/users?id=1\";\n" +
	"fetch('https://cdn.example.com/app.js');\n" +
	"img.src = \"../images/logo.png\";\n" +
	"let u = `//static.example.com/x.css`;\n" +
	"const p = 'config.json';\n" +
	"route('/admin/settings');\n" +
	"x = \"just text no slash\";\n" +
	"y = \"report.pdfX\";\n" // pdf not in list -> skipped

func values(ls []Link) map[string]Link {
	m := make(map[string]Link, len(ls))
	for _, l := range ls {
		m[l.Value] = l
	}
	return m
}

func TestFindBasic(t *testing.T) {
	got := values(Find(sample, Options{}))
	for _, want := range []string{"/api/v1/users?id=1", "https://cdn.example.com/app.js", "../images/logo.png", "//static.example.com/x.css", "config.json", "/admin/settings"} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing %q (got %v)", want, keys(got))
		}
	}
	if _, ok := got["just text no slash"]; ok {
		t.Error("plain text matched")
	}
}

func TestAbsoluteClassification(t *testing.T) {
	got := values(Find(sample, Options{}))
	if !got["https://cdn.example.com/app.js"].Absolute {
		t.Error("https URL not marked absolute")
	}
	if !got["//static.example.com/x.css"].Absolute {
		t.Error("scheme-relative URL not marked absolute")
	}
	if got["/api/v1/users?id=1"].Absolute {
		t.Error("rooted path wrongly marked absolute")
	}
}

func TestFilters(t *testing.T) {
	abs := Find(sample, Options{AbsoluteOnly: true})
	for _, l := range abs {
		if !l.Absolute {
			t.Errorf("absolute-only returned %q", l.Value)
		}
	}
	rel := Find(sample, Options{RelativeOnly: true})
	for _, l := range rel {
		if l.Absolute {
			t.Errorf("relative-only returned %q", l.Value)
		}
	}
	if len(abs)+len(rel) != len(Find(sample, Options{})) {
		t.Error("absolute + relative should partition the full set")
	}
}

func TestResolve(t *testing.T) {
	got := values(Find(sample, Options{Base: "https://site.com/a/b"}))
	if got["../images/logo.png"].Resolved != "https://site.com/images/logo.png" {
		t.Errorf("resolved = %q", got["../images/logo.png"].Resolved)
	}
	if got["/api/v1/users?id=1"].Resolved != "https://site.com/api/v1/users?id=1" {
		t.Errorf("resolved rooted = %q", got["/api/v1/users?id=1"].Resolved)
	}
}

func TestDedupeAndSort(t *testing.T) {
	body := `"/a" "/a" "/c" "/b"`
	got := Find(body, Options{})
	if len(got) != 3 {
		t.Fatalf("got %d, want 3", len(got))
	}
	if got[0].Value != "/a" || got[1].Value != "/b" || got[2].Value != "/c" {
		t.Fatalf("not sorted/deduped: %v", keys(values(got)))
	}
}

func keys(m map[string]Link) []string {
	var k []string
	for s := range m {
		k = append(k, s)
	}
	return k
}

func TestRealisticBundle(t *testing.T) {
	// A minified-ish chunk.
	body := `t.ajax({url:"/rest/user/whoami",type:"GET"}),n("./src/app.component.ts"),e.href="https://help.example.com/faq.html"`
	got := values(Find(body, Options{}))
	if _, ok := got["/rest/user/whoami"]; !ok {
		t.Error("missed /rest/user/whoami")
	}
	if _, ok := got["https://help.example.com/faq.html"]; !ok {
		t.Error("missed absolute help URL")
	}
	// Hashed/dotted chunk filenames.
	chunk := values(Find(`s="main.bundle.js";t="app.a1b2c3.chunk.js";u="runtime.css"`, Options{}))
	if _, ok := chunk["main.bundle.js"]; !ok {
		t.Error("missed main.bundle.js")
	}
	if _, ok := chunk["app.a1b2c3.chunk.js"]; !ok {
		t.Error("missed hashed chunk app.a1b2c3.chunk.js")
	}
	_ = strings.TrimSpace
}
