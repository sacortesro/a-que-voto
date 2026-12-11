package scrape_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/sacortesro/a-que-voto/internal/scrape"
)

func TestSpacingPerHost(t *testing.T) {
	c, net := setup(t, always(200), nil)
	t0 := net.now
	for _, u := range []string{"https://a.test/1", "https://a.test/2", "https://a.test/3", "https://b.test/1"} {
		if err := fetch(c, u); err != nil {
			t.Fatal(err)
		}
	}
	for i, w := range []time.Duration{0, 2, 4, 4} {
		if got := net.calls[i].at.Sub(t0); got != w*time.Second {
			t.Errorf("call %d at +%v, want +%vs", i, got, int(w))
		}
	}
}

func TestContextCancelDuringSpacingWait(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	c, net := setup(t, always(200), func(cfg *scrape.Config) {
		cfg.Sleep = func(ctx context.Context, d time.Duration) error { cancel(); return ctx.Err() }
	})
	if _, err := c.Fetch(ctx, "https://a.test/1"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Fetch(ctx, "https://a.test/2"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if len(net.calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(net.calls))
	}
}

func TestIntervalOverridesAndFloor(t *testing.T) {
	for name, tc := range map[string]struct {
		cfg  time.Duration
		set  time.Duration
		want time.Duration
	}{
		"SetInterval raises":       {0, 5 * time.Second, 5 * time.Second},
		"SetInterval cannot lower": {0, time.Second, 2 * time.Second},
		"Config.Interval raises":   {3 * time.Second, 0, 3 * time.Second},
		"Config.Interval floor":    {time.Second, 0, 2 * time.Second},
	} {
		c, net := setup(t, always(200), func(cfg *scrape.Config) { cfg.Interval = tc.cfg })
		c.SetInterval("a.test", tc.set)
		t0 := net.now
		_, _ = fetch(c, "https://a.test/x"), fetch(c, "https://a.test/x")
		if got := net.calls[1].at.Sub(t0); got != tc.want {
			t.Errorf("%s: gap = %v, want %v", name, got, tc.want)
		}
	}
}

func TestRetriesAreThrottled(t *testing.T) {
	for name, tc := range map[string]struct {
		interval time.Duration
		rand     float64
		want     time.Duration
	}{
		"spacing longer than backoff": {5 * time.Second, 0, 5 * time.Second},
		"backoff longer than spacing": {0, 1, 3 * time.Second},
	} {
		c, net := setup(t, func(n int, _ *http.Request) (*http.Response, error) {
			if n == 1 {
				return resp(503, ""), nil
			}
			return resp(200, ""), nil
		}, func(cfg *scrape.Config) {
			cfg.Interval = tc.interval
			cfg.Rand = func() float64 { return tc.rand }
		})
		if err := fetch(c, "https://a.test/x"); err != nil {
			t.Fatal(name, err)
		}
		if got := net.calls[1].at.Sub(net.calls[0].at); got != tc.want {
			t.Errorf("%s: retry gap = %v, want %v", name, got, tc.want)
		}
	}
}
