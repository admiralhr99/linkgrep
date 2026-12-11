package main

import "testing"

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
