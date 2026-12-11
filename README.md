# linkgrep

Extract **endpoints — URLs and paths — from text, JavaScript and HTML** with a single tuned regular expression. Point it at a JS bundle or an HTML page and it pulls out absolute URLs, scheme-relative URLs, rooted and relative paths, and interesting bare filenames (`.js`, `.json`, `.php`, `.bak`, …).

## Install

```bash
go install github.com/admiralhr99/linkgrep/cmd/linkgrep@latest
```

Requires Go 1.27.5+ (fetched automatically with the default `GOTOOLCHAIN=auto`).

## Usage

```
linkgrep -u https://example.com/app.js         # fetch and extract
katana -u https://example.com -silent | linkgrep -l -   # fetch every crawled URL, extract from each
linkgrep -l urls.txt -c 20 -json                # JSON lines include the page each endpoint came from
cat bundle.js | linkgrep                        # from stdin
linkgrep -f bundle.js -base https://example.com # resolve relatives to absolute
linkgrep -u https://example.com/ -a             # absolute URLs only
linkgrep -u https://example.com/ -r             # relative paths only
linkgrep -u https://example.com/app.js -json

  -u string         Fetch this URL and extract from its body
  -l string         Fetch every URL in this file (- for stdin) and extract from each
  -c int            Concurrent fetches with -l (default 10)
  -f string         Read input from this file (default: stdin; -u, -f and -l are exclusive)
  -base string      Base URL for resolving relative links (defaults to -u, or to each page with -l)
  -a                Only output absolute URLs
  -r                Only output relative paths
  -json             JSON lines (value, absolute, resolved, and source with -l)
  -k                Skip TLS verification for -u
  -timeout duration HTTP timeout for -u (default 20s)
  -version          Print version and exit
```

## What it matches

- Absolute / scheme-relative URLs: `https://cdn.example.com/x.js`, `//static.example.com/y.css`, including IP, `localhost`, IPv6, port and userinfo hosts: `http://10.0.0.5:8080/admin`, `https://[::1]:8443/x`
- Absolute URLs in plain text, logs and comments, without quotes (trailing sentence punctuation is dropped)
- JSON/JS-escaped slashes: `https:\/\/api.example.com\/v1`, `\u002Fapi\u002Finternal`
- Rooted and dot-relative paths: `/api/v1/users?id=1`, `../images/logo.png`, and router/template paths: `/:owner/:repo`, `/@vite/client`, `/{tenant}/settings`, `/#/admin/users`, `/?page=2`, `/${user}/settings` (a path that is nothing but placeholders, like `/${e}` or `/:$1`, is skipped)
- Endpoints on their own line or between escaped line breaks, not only in quotes: a plain list of paths, `"text\n/api/v1/x\nmore"`
- Quoted paths with spaces when they end in a file extension: `"/files/My Document.pdf"`
- HTML inside JS strings: `"<a href=\"/foo\">"` gives `/foo` (no trailing backslash)
- `dir/file.ext` with optional query, and dotted/hashed chunk names: `main.bundle.js`, `app.a1b2c3.chunk.js`
- Bare files with an interesting extension: `config.json`, `backup.sql`, `schema.graphql`, `service.wsdl`, `main.js.map`, `app.module.ts`, `settings.properties`, `index.cfm`, `search.pl`, `Service.asmx`, `upload.ashx`, `test.cgi`...

Each endpoint is printed once. With `-l`, pages are fetched concurrently, relative links resolve against the page they were found on, output streams as each page finishes, and the exit status is 1 only if no URL could be fetched.

Template placeholders survive resolution: `/tpl/${id}/edit` resolves to `https://example.com/tpl/${id}/edit`, not `$%7Bid%7D`. `-u example.com/app.js` (no scheme) is fetched over https and relative links resolve against it. A 4xx/5xx answer to `-u` prints a warning but is still scanned.

Pairs well with a crawler or JS collector upstream and with `anew`/`znew` downstream for deduplication.
