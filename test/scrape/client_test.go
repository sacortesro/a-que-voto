package scrape_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sacortesro/a-que-voto/internal/scrape"
)

type call struct {
	at time.Time
	ua string
}

type fakeNet struct {
	now   time.Time
	calls []call
	reply func(n int, r *http.Request) (*http.Response, error)
}

func (f *fakeNet) Now() time.Time { return f.now }

func (f *fakeNet) Sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.now = f.now.Add(d)
	return nil
}

func (f *fakeNet) RoundTrip(r *http.Request) (*http.Response, error) {
	f.calls = append(f.calls, call{f.now, r.Header.Get("User-Agent")})
	return f.reply(len(f.calls), r)
}

func resp(code int, body string, hdr ...string) *http.Response {
	h := http.Header{}
	for i := 0; i+1 < len(hdr); i += 2 {
		h.Set(hdr[i], hdr[i+1])
	}
	return &http.Response{StatusCode: code, Header: h, Body: io.NopCloser(strings.NewReader(body))}
}

func always(code int, hdr ...string) func(int, *http.Request) (*http.Response, error) {
	return func(int, *http.Request) (*http.Response, error) { return resp(code, "", hdr...), nil }
}

func setup(t *testing.T, reply func(int, *http.Request) (*http.Response, error), mod func(*scrape.Config)) (*scrape.Client, *fakeNet) {
	t.Helper()
	net := &fakeNet{now: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC), reply: reply}
	cfg := scrape.Config{
		ContactURL: "https://example.org/contact",
		Transport:  net,
		Now:        net.Now,
		Sleep:      net.Sleep,
		Rand:       func() float64 { return 0 },
	}
	if mod != nil {
		mod(&cfg)
	}
	c, err := scrape.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return c, net
}

func fetch(c *scrape.Client, url string) error {
	_, err := c.Fetch(context.Background(), url)
	return err
}

func wantStatus(t *testing.T, err error, code int) {
	t.Helper()
	var se *scrape.StatusError
	if !errors.As(err, &se) || se.Code != code {
		t.Fatalf("err = %v, want StatusError %d", err, code)
	}
}

func TestNewRequiresValidContactURL(t *testing.T) {
	for _, bad := range []string{"", "   ", "example.org", "ftp://example.org", "http://"} {
		if _, err := scrape.New(scrape.Config{ContactURL: bad}); !errors.Is(err, scrape.ErrNoContact) {
			t.Errorf("contact %q: err = %v, want ErrNoContact", bad, err)
		}
	}
}

func TestRetryAfterHonoured(t *testing.T) {
	for name, header := range map[string]func(time.Time) string{
		"seconds": func(time.Time) string { return "7" },
		"date":    func(now time.Time) string { return now.Add(7 * time.Second).Format(http.TimeFormat) },
	} {
		var h string
		c, net := setup(t, func(n int, _ *http.Request) (*http.Response, error) {
			if n == 1 {
				return resp(429, "", "Retry-After", h), nil
			}
			return resp(200, "ok"), nil
		}, nil)
		h = header(net.now)
		if err := fetch(c, "https://a.test/x"); err != nil {
			t.Fatal(name, err)
		}
		if got := net.calls[1].at.Sub(net.calls[0].at); len(net.calls) != 2 || got < 7*time.Second {
			t.Errorf("%s: calls=%d gap=%v, want gap >= 7s", name, len(net.calls), got)
		}
	}
}

func TestPermanent503BacksOffExponentially(t *testing.T) {
	c, net := setup(t, always(503), func(cfg *scrape.Config) { cfg.MaxAttempts = 8 })
	wantStatus(t, fetch(c, "https://a.test/x"), 503)
	if len(net.calls) != 8 {
		t.Fatalf("calls = %d, want 8", len(net.calls))
	}
	for i, w := range []time.Duration{2, 4, 8, 16, 30, 30, 30} {
		if gap := net.calls[i+1].at.Sub(net.calls[i].at); gap != w*time.Second {
			t.Errorf("retry %d: gap %v, want %vs", i, gap, w)
		}
	}
}

func TestRetryPolicy(t *testing.T) {
	tests := []struct {
		name  string
		reply func(int, *http.Request) (*http.Response, error)
		calls int
		code  int
	}{
		{"default cap is 4 attempts", always(500), 4, 500},
		{"404 is not retried", always(404), 1, 404},
		{"501 is not retried", always(501), 1, 501},
		{"505 is not retried", always(505), 1, 505},
		{"Retry-After over 5 minutes gives up", always(429, "Retry-After", "301"), 1, 429},
		{"network error then 200", func(n int, _ *http.Request) (*http.Response, error) {
			if n == 1 {
				return nil, errors.New("connection reset")
			}
			return resp(200, "ok"), nil
		}, 2, 0},
	}
	for _, tc := range tests {
		c, net := setup(t, tc.reply, nil)
		err := fetch(c, "https://a.test/x")
		if tc.code != 0 {
			wantStatus(t, err, tc.code)
		} else if err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		if len(net.calls) != tc.calls {
			t.Errorf("%s: calls = %d, want %d", tc.name, len(net.calls), tc.calls)
		}
		if want := "AQV-scraper/0.1 (+https://example.org/contact)"; net.calls[0].ua != want {
			t.Errorf("%s: UA = %q, want %q", tc.name, net.calls[0].ua, want)
		}
	}
}

func TestContextCancelDuringBackoff(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	c, net := setup(t, always(503), func(cfg *scrape.Config) {
		cfg.Sleep = func(ctx context.Context, d time.Duration) error { cancel(); return ctx.Err() }
	})
	if _, err := c.Fetch(ctx, "https://a.test/x"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if len(net.calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(net.calls))
	}
}

func TestBodyLimit(t *testing.T) {
	for max, wantErr := range map[int64]bool{9: true, 10: false} {
		c, _ := setup(t, func(int, *http.Request) (*http.Response, error) { return resp(200, "0123456789"), nil }, func(cfg *scrape.Config) { cfg.MaxBody = max })
		p, err := c.Fetch(context.Background(), "https://a.test/x")
		if errors.Is(err, scrape.ErrBodyTooLarge) != wantErr || (err == nil) == (p == nil) {
			t.Errorf("max %d: page %v err %v, want too-large=%v", max, p, err, wantErr)
		}
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	c, net := setup(t, always(302, "Location", "https://a.test/again"), nil)
	wantStatus(t, fetch(c, "https://a.test/x"), 302)
	if len(net.calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(net.calls))
	}
}

func TestInvalidURLIsNotRetried(t *testing.T) {
	for _, u := range []string{"ftp://a.test/x", "http://[::1", "://bad", "/relative", ""} {
		c, net := setup(t, always(200), nil)
		t0 := net.now
		if err := fetch(c, u); err == nil {
			t.Errorf("%q: want error", u)
		}
		if len(net.calls) != 0 || !net.now.Equal(t0) {
			t.Errorf("%q: calls=%d slept=%v, want 0 and no sleep", u, len(net.calls), net.now.Sub(t0))
		}
	}
}

func TestRetryAfterEdgeCases(t *testing.T) {
	for name, tc := range map[string]struct {
		header func(time.Time) string
		gap    time.Duration
	}{
		"negative":   {func(time.Time) string { return "-5" }, 2 * time.Second},
		"garbage":    {func(time.Time) string { return "soon" }, 2 * time.Second},
		"past date":  {func(now time.Time) string { return now.Add(-time.Hour).Format(http.TimeFormat) }, 2 * time.Second},
		"exactly 5m": {func(time.Time) string { return "300" }, 300 * time.Second},
	} {
		var h string
		c, net := setup(t, func(n int, _ *http.Request) (*http.Response, error) {
			if n == 1 {
				return resp(429, "", "Retry-After", h), nil
			}
			return resp(200, "ok"), nil
		}, nil)
		h = tc.header(net.now)
		if err := fetch(c, "https://a.test/x"); err != nil {
			t.Fatal(name, err)
		}
		if got := net.calls[1].at.Sub(net.calls[0].at); got != tc.gap {
			t.Errorf("%s: gap = %v, want %v", name, got, tc.gap)
		}
	}
}

func TestHugeRetryAfterGivesUp(t *testing.T) {
	c, net := setup(t, always(429, "Retry-After", "10000000000"), nil)
	wantStatus(t, fetch(c, "https://a.test/x"), 429)
	if len(net.calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(net.calls))
	}
}

func TestJitterRange(t *testing.T) {
	for r, want := range map[float64]time.Duration{0: 2 * time.Second, 1: 3 * time.Second} {
		c, net := setup(t, always(503), func(cfg *scrape.Config) {
			cfg.Rand = func() float64 { return r }
			cfg.MaxAttempts = 2
		})
		_ = fetch(c, "https://a.test/x")
		if got := net.calls[1].at.Sub(net.calls[0].at); got != want {
			t.Errorf("rand=%v: wait = %v, want %v", r, got, want)
		}
	}
}
