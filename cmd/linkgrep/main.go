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
	"sync"
	"syscall"
	"time"

	"github.com/admiralhr99/linkgrep/internal/extract"
)

const version = "0.3.0"
const maxBody = 25 << 20

type options struct {
	url          string
	list         string
	concurrency  int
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
	flag.StringVar(&o.list, "l", "", "Fetch every URL in this file (- for stdin) and extract from each, e.g. a crawler's output")
	flag.IntVar(&o.concurrency, "c", 10, "Concurrent fetches with -l")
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
	if n := btoi(o.url != "") + btoi(o.file != "") + btoi(o.list != ""); n > 1 {
		fmt.Fprintln(os.Stderr, "error: -u, -f and -l are mutually exclusive")
		return 2
	}
	if o.concurrency < 1 {
		fmt.Fprintln(os.Stderr, "error: -c must be at least 1")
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

	out := bufio.NewWriter(os.Stdout)
	var code int
	if o.list != "" {
		code = runList(ctx, o, out)
	} else {
		code = runOne(ctx, o, out)
	}
	if err := out.Flush(); err != nil && code == 0 && !errors.Is(err, syscall.EPIPE) {
		fmt.Fprintf(os.Stderr, "error: writing output: %v\n", err)
		return 1
	}
	return code
}

func runOne(ctx context.Context, o options, out *bufio.Writer) int {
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
	w := newWriter(out, o.jsonOut)
	for _, l := range links {
		if err := w.write(l); err != nil {
			return writeErr(err)
		}
	}
	return 0
}

// runList fetches every URL in the -l list concurrently and prints each
// endpoint once across all of them, resolved against the page it came from
// (or -base), as soon as that page is done.
func runList(ctx context.Context, o options, out *bufio.Writer) int {
	urls, err := readURLList(o.list)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	if len(urls) == 0 {
		fmt.Fprintln(os.Stderr, "error: -l: no URLs")
		return 2
	}
	client := newClient(o)
	type result struct {
		url   string
		links []extract.Link
		err   error
	}
	jobs := make(chan string)
	results := make(chan result)
	var wg sync.WaitGroup
	for i := 0; i < min(o.concurrency, len(urls)); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for u := range jobs {
				body, err := fetch(ctx, client, u)
				r := result{url: u, err: err}
				if err == nil {
					base := o.base
					if base == "" {
						base = u
					}
					r.links = extract.Find(body, extract.Options{
						Base:         base,
						AbsoluteOnly: o.absoluteOnly,
						RelativeOnly: o.relativeOnly,
					})
				}
				select {
				case results <- r:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for _, u := range urls {
			select {
			case jobs <- u:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() { wg.Wait(); close(results) }()

	w := newWriter(out, o.jsonOut)
	failed := 0
	var werr error
	for r := range results {
		if r.err != nil {
			failed++
			if ctx.Err() == nil {
				fmt.Fprintf(os.Stderr, "warning: %s: %v\n", r.url, r.err)
			}
			continue
		}
		if werr != nil {
			continue // keep draining so the workers can finish
		}
		for _, l := range r.links {
			l.Source = r.url
			if werr = w.write(l); werr != nil {
				break
			}
		}
		if werr == nil {
			werr = out.Flush() // stream: a pipe sees each page as it's done
		}
	}
	switch {
	case werr != nil:
		return writeErr(werr)
	case ctx.Err() != nil:
		return 130
	case failed == len(urls):
		return 1 // nothing could be fetched
	}
	return 0
}

// writer prints each endpoint once: the resolved URL when there is one,
// otherwise the value as found; with -json, one object per endpoint.
type writer struct {
	out  *bufio.Writer
	enc  *json.Encoder
	seen map[string]bool
}

func newWriter(out *bufio.Writer, jsonOut bool) *writer {
	w := &writer{out: out, seen: make(map[string]bool)}
	if jsonOut {
		w.enc = json.NewEncoder(out)
	}
	return w
}

func (w *writer) write(l extract.Link) error {
	s := l.Value
	if l.Resolved != "" {
		s = l.Resolved
	}
	if w.seen[s] {
		return nil
	}
	w.seen[s] = true
	if w.enc != nil {
		return w.enc.Encode(l)
	}
	_, err := fmt.Fprintln(w.out, s)
	return err
}

func writeErr(err error) int {
	if errors.Is(err, syscall.EPIPE) {
		return 0 // reader went away (| head)
	}
	fmt.Fprintf(os.Stderr, "error: writing output: %v\n", err)
	return 1
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// readURLList reads one URL per line from path ("-" is stdin), skipping
// blanks, # comments and repeats; scheme-less entries get https://.
func readURLList(path string) ([]string, error) {
	var r io.Reader = os.Stdin
	if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		r = f
	} else if fi, err := os.Stdin.Stat(); err != nil || fi.Mode()&os.ModeCharDevice != 0 {
		return nil, fmt.Errorf("-l -: nothing piped on stdin")
	}
	var urls []string
	seen := make(map[string]bool)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		u := strings.TrimSpace(sc.Text())
		if u == "" || strings.HasPrefix(u, "#") {
			continue
		}
		u = withScheme(u)
		if !seen[u] {
			seen[u] = true
			urls = append(urls, u)
		}
	}
	return urls, sc.Err()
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
		return fetch(ctx, newClient(o), o.url)
	case o.file != "":
		b, err := os.ReadFile(o.file)
		return string(b), err
	default:
		fi, err := os.Stdin.Stat()
		if err != nil || fi.Mode()&os.ModeCharDevice != 0 {
			return "", fmt.Errorf("no input: use -u, -f, -l, or pipe data on stdin")
		}
		b, err := io.ReadAll(io.LimitReader(os.Stdin, maxBody))
		return string(b), err
	}
}

func newClient(o options) *http.Client {
	return &http.Client{
		Timeout: o.timeout,
		Transport: &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			TLSClientConfig:     &tls.Config{InsecureSkipVerify: o.insecure},
			MaxIdleConnsPerHost: o.concurrency,
		},
	}
}

func fetch(ctx context.Context, client *http.Client, u string) (string, error) {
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
