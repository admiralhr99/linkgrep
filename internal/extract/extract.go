// Package extract pulls endpoints — relative and absolute URLs, and paths —
// out of text such as JavaScript bundles and HTML, using a single tuned
// regular expression.
package extract

import (
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// q is the set of delimiters an endpoint is quoted with.
const q = "\"'`"

// linkPattern matches endpoints the way LinkFinder-style tools do: quoted
// absolute URLs, scheme-relative URLs, rooted and relative paths, and bare
// filenames with a known extension. The surrounding delimiters keep matches
// anchored to string and attribute boundaries. Written for Go's RE2 engine:
// no backreferences, and character classes avoid literal grouping parens.
var linkPattern = regexp.MustCompile(`[` + q + `](` +
	// 1. Absolute or scheme-relative URL
	`(?:[a-zA-Z][a-zA-Z0-9+.-]{0,9}://|//)[^` + q + `/]+\.[a-zA-Z]{2,}[^` + q + `]*` +
	`|` +
	// 2. Rooted or dot-relative path (first char after the slash must be a
	//    normal path character, which rules out "//" comments and globs)
	`(?:/|\./|\.\./)[a-zA-Z0-9_~\-.][^` + q + `<>,;|*()\s]*` +
	`|` +
	// 3. dir/file.ext with optional query or subpath
	`[a-zA-Z0-9_\-/]+/[a-zA-Z0-9_\-/]+\.(?:[a-zA-Z]{1,4}|action)(?:[?/][^` + q + `]*)?` +
	`|` +
	// 4. Bare file.ext with an interesting extension, dotted/hashed names
	//    included (main.bundle.js, app.a1b2c3.js)
	`[a-zA-Z0-9_\-]+(?:\.[a-zA-Z0-9_\-]+)*\.(?:php|asp|aspx|jsp|json|js|action|html?|xml|ya?ml|bak|do|txt|xls|xlsx|zip|tar|gz|sql|config|env)(?:\?[^` + q + `]*)?` +
	`)[` + q + `]`)

// Link is one extracted endpoint.
type Link struct {
	Value    string `json:"value"`              // exactly as found
	Absolute bool   `json:"absolute"`           // has a scheme or is scheme-relative
	Resolved string `json:"resolved,omitempty"` // resolved against the base URL, when one is given
}

// Options controls extraction.
type Options struct {
	Base         string // base URL for resolving relative links (optional)
	AbsoluteOnly bool
	RelativeOnly bool
}

// Find extracts the unique endpoints in body, sorted. base, when set, is used
// to resolve relative links into absolute ones.
func Find(body string, opt Options) []Link {
	var baseURL *url.URL
	if opt.Base != "" {
		baseURL, _ = url.Parse(opt.Base)
	}
	seen := make(map[string]struct{})
	var out []Link
	for _, m := range linkPattern.FindAllStringSubmatch(body, -1) {
		val := m[1]
		if val == "" {
			continue
		}
		abs := isAbsolute(val)
		if opt.AbsoluteOnly && !abs {
			continue
		}
		if opt.RelativeOnly && abs {
			continue
		}
		if _, ok := seen[val]; ok {
			continue
		}
		seen[val] = struct{}{}
		link := Link{Value: val, Absolute: abs}
		if baseURL != nil {
			if ref, err := url.Parse(val); err == nil {
				link.Resolved = baseURL.ResolveReference(ref).String()
			}
		}
		out = append(out, link)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Value < out[j].Value })
	return out
}

func isAbsolute(v string) bool {
	if strings.HasPrefix(v, "//") {
		return true
	}
	if i := strings.Index(v, "://"); i > 0 && i < 12 {
		return true
	}
	return false
}
