// Command linkgrep extracts endpoints (URLs and paths) from text, JavaScript
// and HTML. Feed it files or piped content, or point it at a URL to fetch and
// scan.
package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/admiralhr99/linkgrep/internal/extract"
)

const version = "0.2.0"
const maxBody = 25 << 20

type options struct {
	url          string
	file         string
	base         string
	absoluteOnly bool
	relativeOnly bool
	jsonOut      bool
	timeout      time.Duration
	insecure     bool
	showVersion  bool
}

func main() { os.Exit(run()) }

func run() int {
	var o options
	flag.StringVar(&o.url, "u", "", "Fetch this URL and extract from its body")
	flag.StringVar(&o.file, "f", "", "Read input from this file (default: stdin)")
	flag.StringVar(&o.base, "base", "", "Base URL for resolving relative links (defaults to -u when set)")
	flag.BoolVar(&o.absoluteOnly, "a", false, "Only output absolute URLs")
	flag.BoolVar(&o.relativeOnly, "r", false, "Only output relative paths")
	flag.BoolVar(&o.jsonOut, "json", false, "Output JSON lines")
	flag.DurationVar(&o.timeout, "timeout", 20*time.Second, "HTTP timeout for -u")
	flag.BoolVar(&o.insecure, "k", false, "Skip TLS verification for -u")
	flag.BoolVar(&o.showVersion, "version", false, "Print version and exit")
	flag.Parse()

	if o.showVersion {
		fmt.Println("linkgrep", version)
		return 0
	}
	if o.absoluteOnly && o.relativeOnly {
		fmt.Fprintln(os.Stderr, "error: -a and -r are mutually exclusive")
		return 2
	}
	if o.url != "" && o.file != "" {
		fmt.Fprintln(os.Stderr, "error: -u and -f are mutually exclusive")
		return 2
	}
	// "example.com/app.js" is fetched over https, so resolve against that
	// too; a scheme-less base would otherwise parse as a bare path.
	o.url = withScheme(o.url)
	o.base = withScheme(o.base)
	if o.base == "" {
		o.base = o.url
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	body, err := readInput(ctx, o)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	links := extract.Find(body, extract.Options{
		Base:         o.base,
		AbsoluteOnly: o.absoluteOnly,
		RelativeOnly: o.relativeOnly,
	})

	out := bufio.NewWriter(os.Stdout)
	enc := json.NewEncoder(out)
	var werr error
	for _, l := range links {
		if o.jsonOut {
			werr = enc.Encode(l)
		} else if l.Resolved != "" {
			_, werr = fmt.Fprintln(out, l.Resolved)
		} else {
			_, werr = fmt.Fprintln(out, l.Value)
		}
		if werr != nil {
			break
		}
	}
	if err := out.Flush(); werr == nil {
		werr = err
	}
	if werr != nil && !errors.Is(werr, syscall.EPIPE) {
		fmt.Fprintf(os.Stderr, "error: writing output: %v\n", werr)
		return 1
	}
	return 0
}

// withScheme adds https:// to a URL given without a scheme.
func withScheme(u string) string {
	u = strings.TrimSpace(u)
	if u == "" || strings.Contains(u, "://") {
		return u
	}
	return "https://" + strings.TrimPrefix(u, "//")
}

func readInput(ctx context.Context, o options) (string, error) {
	switch {
	case o.url != "":
		return fetch(ctx, o)
	case o.file != "":
		b, err := os.ReadFile(o.file)
		return string(b), err
	default:
		fi, err := os.Stdin.Stat()
		if err != nil || fi.Mode()&os.ModeCharDevice != 0 {
			return "", fmt.Errorf("no input: use -u, -f, or pipe data on stdin")
		}
		b, err := io.ReadAll(io.LimitReader(os.Stdin, maxBody))
		return string(b), err
	}
}

func fetch(ctx context.Context, o options) (string, error) {
	u := o.url
	client := &http.Client{
		Timeout: o.timeout,
		Transport: &http.Transport{
			Proxy:           http.ProxyFromEnvironment,
			TLSClientConfig: &tls.Config{InsecureSkipVerify: o.insecure},
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "linkgrep/"+version)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		// Error pages often still link to real endpoints, so keep going.
		fmt.Fprintf(os.Stderr, "warning: %s returned HTTP %s\n", u, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	return string(b), err
}
