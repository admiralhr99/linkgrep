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
cat bundle.js | linkgrep                        # from stdin
linkgrep -f bundle.js -base https://example.com # resolve relatives to absolute
linkgrep -u https://example.com/ -a             # absolute URLs only
linkgrep -u https://example.com/ -r             # relative paths only
linkgrep -u https://example.com/app.js -json

  -u string         Fetch this URL and extract from its body
  -f string         Read input from this file (default: stdin)
  -base string      Base URL for resolving relative links (defaults to -u)
  -a                Only output absolute URLs
  -r                Only output relative paths
  -json             JSON lines (value, absolute, resolved)
  -k                Skip TLS verification for -u
  -timeout duration HTTP timeout for -u (default 20s)
  -version          Print version and exit
```

## What it matches

- Absolute / scheme-relative URLs: `https://cdn.example.com/x.js`, `//static.example.com/y.css`
- Rooted and dot-relative paths: `/api/v1/users?id=1`, `../images/logo.png`
- `dir/file.ext` with optional query, and dotted/hashed chunk names: `main.bundle.js`, `app.a1b2c3.chunk.js`
- Bare files with an interesting extension: `config.json`, `backup.sql`

Pairs well with a crawler or JS collector upstream and with `anew`/`znew` downstream for deduplication.
