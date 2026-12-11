// Command linkgrep extracts endpoints (URLs and paths) from text, JavaScript
// and HTML. Feed it files or piped content, or point it at a URL to fetch and
// scan.
package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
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

const version = "0.1.0"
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
	defer out.Flush()
	enc := json.NewEncoder(out)
	for _, l := range links {
		if o.jsonOut {
			enc.Encode(l)
			continue
		}
		if l.Resolved != "" {
			fmt.Fprintln(out, l.Resolved)
		} else {
			fmt.Fprintln(out, l.Value)
		}
	}
	return 0
}

func readInput(ctx context.Context, o options) (string, error) {
	switch {
	case o.url != "":
		return fetch(ctx, o)
	case o.file != "":
		b, err := os.ReadFile(o.file)
		return string(b), err
	default:
		fi, _ := os.Stdin.Stat()
		if fi.Mode()&os.ModeCharDevice != 0 {
			return "", fmt.Errorf("no input: use -u, -f, or pipe data on stdin")
		}
		b, err := io.ReadAll(io.LimitReader(os.Stdin, maxBody))
		return string(b), err
	}
}

func fetch(ctx context.Context, o options) (string, error) {
	u := o.url
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		u = "https://" + u
	}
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
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	return string(b), err
}
