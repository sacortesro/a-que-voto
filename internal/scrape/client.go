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
	MaxAttempts int
	MaxBody     int64
	Rand        func() float64
}

// Client is a polite HTTP client.
type Client struct {
	http *http.Client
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
	return &Client{http: &http.Client{Transport: &uaTransport{base: cfg.Transport, ua: ua}, CheckRedirect: refuseRedirects}, cfg: cfg}, nil
}

type uaTransport struct {
	base http.RoundTripper
	ua   string
}

func (t *uaTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("User-Agent", t.ua)
	return t.base.RoundTrip(r)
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
	return &Page{URL: rawURL, Status: res.StatusCode, Header: res.Header, Body: body}, 0, nil
}

func refuseRedirects(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func sleepCtx(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
