package scrape

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const Version = "0.1"
const maxRedirects = 5

// Page is a fetched response.
type Page struct {
	URL    string
	Status int
	Header http.Header
	Body   []byte
}

// Fetcher retrieves a page politely.
type Fetcher interface {
	Fetch(ctx context.Context, url string) (*Page, error)
}

// Config configures a Client; zero values pick safe defaults.
type Config struct {
	ContactURL  string
	Transport   http.RoundTripper
	Now         func() time.Time
	Sleep       func(ctx context.Context, d time.Duration) error
	Interval    time.Duration
	MaxAttempts int
	MaxBody     int64
	Rand        func() float64
}

// Client is a polite HTTP client.
type Client struct {
	http *http.Client
	lim  *limiter
	cfg  Config
}

// New builds a Client; it fails unless ContactURL is an absolute http(s) URL.
func New(cfg Config) (*Client, error) {
	contact := strings.TrimSpace(cfg.ContactURL)
	u, err := url.Parse(contact)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, ErrNoContact
	}
	cfg.MaxAttempts = cmp.Or(cfg.MaxAttempts, 4)
	cfg.MaxBody = cmp.Or(cfg.MaxBody, 20<<20)
	if cfg.Transport == nil {
		cfg.Transport = http.DefaultTransport
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Sleep == nil {
		cfg.Sleep = sleepCtx
	}
	if cfg.Rand == nil {
		cfg.Rand = rand.Float64
	}
	ua := "AQV-scraper/" + Version + " (+" + contact + ")"
	lim := &limiter{next: map[string]time.Time{}, interval: map[string]time.Duration{}, def: max(cfg.Interval, minInterval), now: cfg.Now, sleep: cfg.Sleep}
	return &Client{http: &http.Client{Transport: &politeTransport{base: cfg.Transport, ua: ua, lim: lim}, CheckRedirect: checkRedirect}, lim: lim, cfg: cfg}, nil
}

// Fetch GETs rawURL, retrying transient failures.
func (c *Client) Fetch(ctx context.Context, rawURL string) (*Page, error) {
	if u, err := url.Parse(rawURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%w: %q", ErrInvalidURL, rawURL)
	}
	for n := 0; ; n++ {
		page, retryAfter, err := c.once(ctx, rawURL)
		if err == nil {
			return page, nil
		}
		if cerr := ctx.Err(); cerr != nil {
			return nil, cerr
		}
		if !retryable(err) || retryAfter > maxRetryAfter || n+1 >= c.cfg.MaxAttempts {
			return nil, err
		}
		if err := c.cfg.Sleep(ctx, max(jitter(backoff(n), c.cfg.Rand()), retryAfter)); err != nil {
			return nil, err
		}
	}
}

func (c *Client) once(ctx context.Context, rawURL string) (*Page, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil, parseRetryAfter(res.Header.Get("Retry-After"), c.cfg.Now()), &StatusError{Code: res.StatusCode, URL: rawURL}
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, c.cfg.MaxBody+1))
	if err != nil {
		return nil, 0, err
	}
	if int64(len(body)) > c.cfg.MaxBody {
		return nil, 0, ErrBodyTooLarge
	}
	return &Page{URL: res.Request.URL.String(), Status: res.StatusCode, Header: res.Header, Body: body}, 0, nil
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	prev := via[len(via)-1].URL
	upgrade := prev.Scheme == "http" && req.URL.Scheme == "https" && port(prev) == "80" && port(req.URL) == "443"
	if len(via) > maxRedirects || prev.Scheme == "https" && req.URL.Scheme != "https" ||
		!strings.EqualFold(prev.Hostname(), req.URL.Hostname()) || port(prev) != port(req.URL) && !upgrade {
		return ErrRedirect
	}
	return nil
}

func port(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// SetInterval sets the minimum spacing for host; it never goes below the client default.
func (c *Client) SetInterval(host string, d time.Duration) {
	c.lim.mu.Lock()
	defer c.lim.mu.Unlock()
	c.lim.interval[strings.ToLower(host)] = d
}
