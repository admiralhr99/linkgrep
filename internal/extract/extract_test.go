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

func TestHostsIPsAndPorts(t *testing.T) {
	body := `a="http://10.0.0.5:8080/admin";b='http://localhost:3000/api';c="https://[::1]:8443/x";` +
		`d="https://user:pw@internal.example.com/p";e="https://x.example.com:8443";f="//192.168.1.1/cfg"`
	got := values(Find(body, Options{}))
	for _, want := range []string{"http://10.0.0.5:8080/admin", "http://localhost:3000/api", "https://[::1]:8443/x",
		"https://user:pw@internal.example.com/p", "https://x.example.com:8443", "//192.168.1.1/cfg"} {
		if !got[want].Absolute {
			t.Errorf("missing absolute %q (got %v)", want, keys(got))
		}
	}
}

func TestBareURLsInText(t *testing.T) {
	text := "Docs at https://api.example.com/v2/users?id=1. Admin (http://10.0.0.5:8080/admin), " +
		"wiki https://en.wikipedia.org/wiki/Foo_(bar) and ws://chat.example.com/socket!"
	got := values(Find(text, Options{}))
	for _, want := range []string{"https://api.example.com/v2/users?id=1", "http://10.0.0.5:8080/admin",
		"https://en.wikipedia.org/wiki/Foo_(bar)", "ws://chat.example.com/socket"} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing %q (got %v)", want, keys(got))
		}
	}
	if len(got) != 4 {
		t.Errorf("unexpected extras: %v", keys(got))
	}
}

func TestEscapedSlashes(t *testing.T) {
	body := `{"next":"https:\/\/x.example.com\/api\/v1?a=1","p":"/api/internal/users","q":"\x2Fhidden\x2Froute"}`
	got := values(Find(body, Options{}))
	for _, want := range []string{"https://x.example.com/api/v1?a=1", "/api/internal/users", "/hidden/route"} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing %q (got %v)", want, keys(got))
		}
	}
}

func TestTemplatePlaceholdersResolved(t *testing.T) {
	got := values(Find("x=`/tpl/${id}/edit`;y='/users/{userId}'", Options{Base: "https://t.example.com/app/"}))
	if r := got["/tpl/${id}/edit"].Resolved; r != "https://t.example.com/tpl/${id}/edit" {
		t.Errorf("resolved = %q", r)
	}
	if r := got["/users/{userId}"].Resolved; r != "https://t.example.com/users/{userId}" {
		t.Errorf("resolved = %q", r)
	}
}

func TestMoreFileExtensions(t *testing.T) {
	body := `a="app.module.ts";b="schema.graphql";c="service.wsdl";d="main.js.map";e="settings.properties";f="chunk.mjs";g="run.log"`
	got := values(Find(body, Options{}))
	for _, want := range []string{"app.module.ts", "schema.graphql", "service.wsdl", "main.js.map", "settings.properties", "chunk.mjs", "run.log"} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing %q (got %v)", want, keys(got))
		}
	}
}

func TestNoFalsePositives(t *testing.T) {
	body := `a="// just a comment";b="1.2.3";c="a.b";d="http://";e="v2.0";f="@scope/pkg"`
	if got := Find(body, Options{}); len(got) != 0 {
		t.Errorf("unexpected matches: %v", got)
	}
}

func TestEndpointFollowedByText(t *testing.T) {
	body := `a="https://example.com/docs for info";b="api/v1/x.php?a=1 and more";c="config.json?v=1 now";` +
		`d="/api/users and more";e="See https://example.com/other for info";f='open config.json?v=2 now'`
	got := values(Find(body, Options{}))
	want := []string{"https://example.com/docs", "api/v1/x.php?a=1", "config.json?v=1", "/api/users", "https://example.com/other"}
	for _, w := range want {
		if _, ok := got[w]; !ok {
			t.Errorf("missing %q (got %v)", w, keys(got))
		}
	}
	if len(got) != len(want) {
		t.Errorf("got %d links, want %d (no copies with trailing text): %v", len(got), len(want), keys(got))
	}
}

func TestOpenTemplateExpressionCut(t *testing.T) {
	body := "a=`/site/keyboard_shortcuts?${new URLSearchParams({x:1})}`;b=`/tpl/${id}/edit`;c=`${base} more`"
	got := values(Find(body, Options{}))
	for _, w := range []string{"/site/keyboard_shortcuts?", "/tpl/${id}/edit"} {
		if _, ok := got[w]; !ok {
			t.Errorf("missing %q (got %v)", w, keys(got))
		}
	}
	if len(got) != 2 {
		t.Errorf("got %v", keys(got))
	}
}

// The cases Pegex's base regex catches: line breaks (real or escaped) as
// delimiters, route/template markers after the slash, cfm/pl files.
func TestPegexBaseCoverage(t *testing.T) {
	body := "var a = \"foo\\n/api/v1/escaped-newline\\nbar\";\n" +
		"/api/v1/line-start-path\n" +
		"./relative/line-start.js\n" +
		`routes = [{path: "/:userId/edit"}, {path: "/@vite/client"}, {p: "/{tenant}/settings"}, {p: "/?page=2"}, {p: "/#/admin/users"}];` + "\n" +
		`x = "index.cfm"; y = "cgi-bin/script.pl"; z = "search.pl?q=1"; w = "report.cfm?id=2"; v = "/${locale}/products";` + "\n" +
		`h = "Service.asmx"; g = "upload.ashx"; f = "/cgi-bin/test.cgi";` + "\n"
	got := values(Find(body, Options{}))
	want := []string{"/api/v1/escaped-newline", "/api/v1/line-start-path", "./relative/line-start.js",
		"/:userId/edit", "/@vite/client", "/{tenant}/settings", "/?page=2", "/#/admin/users",
		"index.cfm", "cgi-bin/script.pl", "search.pl?q=1", "report.cfm?id=2", "/${locale}/products",
		"Service.asmx", "upload.ashx", "/cgi-bin/test.cgi"}
	for _, w := range want {
		if _, ok := got[w]; !ok {
			t.Errorf("missing %q (got %v)", w, keys(got))
		}
	}
	if len(got) != len(want) {
		t.Errorf("got %d endpoints, want %d: %v", len(got), len(want), keys(got))
	}
}

func TestEscapedQuotesInStrings(t *testing.T) {
	body := `x = "<a href=\"/foo/bar\">link</a><img src=\"https://cdn.t.com/i.png\">"; y = '<a href=\'/single\'>'`
	got := values(Find(body, Options{}))
	for _, w := range []string{"/foo/bar", "https://cdn.t.com/i.png", "/single"} {
		if _, ok := got[w]; !ok {
			t.Errorf("missing %q (got %v)", w, keys(got))
		}
	}
	for v := range got {
		if strings.Contains(v, `\`) {
			t.Errorf("backslash kept in %q", v)
		}
	}
}

func TestPlaceholderOnlyRoutesDropped(t *testing.T) {
	body := `a="/${e}"; b="/${n}/${a}"; c="/:$1"; d="/:/"; e="/{id}"; f="/:owner/:repo"; g="/${u}/settings"; h="/404"; i="/#"; j="/?"`
	got := values(Find(body, Options{}))
	for _, w := range []string{"/:owner/:repo", "/${u}/settings", "/404"} {
		if _, ok := got[w]; !ok {
			t.Errorf("missing %q", w)
		}
	}
	for _, bad := range []string{"/${e}", "/${n}/${a}", "/:$1", "/:/", "/{id}", "/#", "/?"} {
		if _, ok := got[bad]; ok {
			t.Errorf("placeholder-only %q reported", bad)
		}
	}
}

func TestSpacedFileNames(t *testing.T) {
	body := `a = "/files/My Document.pdf"; b = "/api/x and more text"; c = "/docs/see the guide"; d = '../img/new logo.png'`
	got := values(Find(body, Options{}))
	for _, w := range []string{"/files/My Document.pdf", "/api/x", "/docs/see", "../img/new logo.png"} {
		if _, ok := got[w]; !ok {
			t.Errorf("missing %q (got %v)", w, keys(got))
		}
	}
	if _, ok := got["/files/My"]; ok {
		t.Error("cut-off /files/My also reported")
	}
}
