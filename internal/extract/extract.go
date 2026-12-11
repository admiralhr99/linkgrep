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
// A match starts at a quote and ends at a quote or at whitespace: a quoted
// string that begins with an endpoint and goes on with text ("api/x.php?a=1
// and more", "https://x.com/docs for info") yields just the endpoint.
var linkPattern = regexp.MustCompile(`[` + q + `](` +
	// 1. Absolute or scheme-relative URL: a domain, localhost, an IPv4 or a
	//    bracketed IPv6 host, optional userinfo and port, then the rest.
	`(?:[a-zA-Z][a-zA-Z0-9+.-]{0,9}://|//)` + hostPattern + `(?:[/?#][^` + q + `\s<>]*)?` +
	`|` +
	// 2. Rooted or dot-relative path (first char after the slash must be a
	//    normal path character, which rules out "//" comments and globs)
	`(?:/|\./|\.\./)[a-zA-Z0-9_~\-.][^` + q + `<>,;|*()\s]*` +
	`|` +
	// 3. dir/file.ext with optional query or subpath
	`[a-zA-Z0-9_\-/]+/[a-zA-Z0-9_\-/]+\.(?:[a-zA-Z]{1,4}|action)(?:[?/][^` + q + `\s<>]*)?` +
	`|` +
	// 4. Bare file.ext with an interesting extension, dotted/hashed names
	//    included (main.bundle.js, app.a1b2c3.js)
	`[a-zA-Z0-9_\-]+(?:\.[a-zA-Z0-9_\-]+)*\.(?:` + fileExts + `)(?:\?[^` + q + `\s<>]*)?` +
	`)(?:[` + q + `]|\s)`)

// hostPattern is the host part of an absolute URL: optional userinfo, then a
// domain with an alphabetic TLD, localhost, an IPv4 address or a bracketed
// IPv6 address, and an optional port.
const hostPattern = `(?:[^` + q + `/?#\s@]+@)?` +
	`(?:[^` + q + `/?#\s:@]+\.[a-zA-Z]{2,}|localhost|\d{1,3}(?:\.\d{1,3}){3}|\[[0-9a-fA-F:.]+\])` +
	`(?::\d{1,5})?`

// fileExts are the extensions a bare file name needs to be reported.
const fileExts = `php|aspx?|jsp|json|mjs|cjs|jsx?|tsx?|map|action|html?|xml|ya?ml|bak|do|txt|log|csv|xlsx?|zip|tar|gz|sql|config|conf|cfg|ini|env|properties|graphql|gql|wsdl|wadl|wasm`

// bareURLPattern finds absolute URLs written without quotes, as in plain
// text, logs, comments or HTML text.
var bareURLPattern = regexp.MustCompile(`(?i)\b(?:https?|wss?|ftp)://` + hostPattern + `(?:[/?#][^\s"'` + "`" + `<>\\^{|}]*)?`)

// unescape undoes the escapes JSON and JavaScript use for slashes, so
// "https:\/\/x.com\/api" and "\u002Fapi\u002Fv1" are found.
var unescaper = strings.NewReplacer(`\/`, `/`, `\u002F`, `/`, `\u002f`, `/`, `\x2F`, `/`, `\x2f`, `/`)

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
	body = unescaper.Replace(body)
	seen := make(map[string]struct{})
	var out []Link
	var candidates []string
	for _, m := range linkPattern.FindAllStringSubmatch(body, -1) {
		candidates = append(candidates, m[1])
	}
	for _, m := range bareURLPattern.FindAllString(body, -1) {
		candidates = append(candidates, trimTrailing(m))
	}
	for _, val := range candidates {
		val = cutOpenPlaceholder(val)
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
				link.Resolved = restorePlaceholders(val, baseURL.ResolveReference(ref).String())
			}
		}
		out = append(out, link)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Value < out[j].Value })
	return out
}

// trimTrailing removes punctuation that ends the sentence rather than the
// URL: "see https://x.com/a." or "(https://x.com/b)". A closing bracket is
// kept when the URL itself opened one (wiki/Foo_(bar)).
func trimTrailing(u string) string {
	for u != "" {
		last := u[len(u)-1]
		switch {
		case strings.IndexByte(".,;:!?*", last) >= 0:
		case last == ')' && strings.Count(u, "(") < strings.Count(u, ")"):
		case last == ']' && strings.Count(u, "[") < strings.Count(u, "]"):
		default:
			return u
		}
		u = u[:len(u)-1]
	}
	return u
}

// cutOpenPlaceholder drops a template expression the match stopped inside
// of: `/a?${new URLSearchParams(q)}` ends at the space, leaving "/a?${new",
// which is cut back to "/a?". Complete placeholders (/tpl/${id}/edit) stay.
func cutOpenPlaceholder(v string) string {
	if i := strings.LastIndex(v, "${"); i >= 0 && !strings.Contains(v[i:], "}") {
		return v[:i]
	}
	return v
}

// restorePlaceholders undoes the escaping url.URL applies to template
// placeholders such as ${id} or {id}, so a resolved link keeps them readable
// (/tpl/${id}/edit, not /tpl/$%7Bid%7D/edit).
func restorePlaceholders(orig, resolved string) string {
	if !strings.ContainsAny(orig, "{}") {
		return resolved
	}
	return strings.NewReplacer("%7B", "{", "%7D", "}", "%7b", "{", "%7d", "}").Replace(resolved)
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
