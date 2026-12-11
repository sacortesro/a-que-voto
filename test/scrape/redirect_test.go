package scrape_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/sacortesro/a-que-voto/internal/scrape"
)

func redirectChain(hops int, loc func(i int) string) func(int, *http.Request) (*http.Response, error) {
	return func(n int, _ *http.Request) (*http.Response, error) {
		if n <= hops {
			return resp(302, "", "Location", loc(n)), nil
		}
		return resp(200, "ok"), nil
	}
}

func TestRedirectPolicy(t *testing.T) {
	tests := []struct {
		name  string
		start string
		hops  int
		loc   func(i int) string
		final string
		calls int
		err   error
	}{
		{"same host", "https://a.test/x", 1, func(int) string { return "https://a.test/final" }, "https://a.test/final", 2, nil},
		{"relative location", "https://a.test/x", 1, func(int) string { return "/final" }, "https://a.test/final", 2, nil},
		{"case-insensitive host", "https://a.test/x", 1, func(int) string { return "https://A.TEST/final" }, "https://A.TEST/final", 2, nil},
		{"explicit default https port", "https://a.test/x", 1, func(int) string { return "https://a.test:443/final" }, "https://a.test:443/final", 2, nil},
		{"explicit default http port", "http://a.test/x", 1, func(int) string { return "http://a.test:80/final" }, "http://a.test:80/final", 2, nil},
		{"five hops", "https://a.test/x", 5, func(i int) string { return fmt.Sprintf("https://a.test/h%d", i) }, "https://a.test/h5", 6, nil},
		{"sixth hop refused", "https://a.test/x", 6, func(i int) string { return fmt.Sprintf("https://a.test/h%d", i) }, "", 6, scrape.ErrRedirect},
		{"cross host", "https://a.test/x", 1, func(int) string { return "https://evil.test/x" }, "", 1, scrape.ErrRedirect},
		{"other port", "https://a.test/x", 1, func(int) string { return "https://a.test:8443/x" }, "", 1, scrape.ErrRedirect},
		{"http to https upgrade", "http://a.test/x", 1, func(int) string { return "https://a.test/y" }, "https://a.test/y", 2, nil},
		{"upgrade from non-default port", "http://a.test:8080/x", 1, func(int) string { return "https://a.test/x" }, "", 1, scrape.ErrRedirect},
		{"upgrade to non-default port", "http://a.test/x", 1, func(int) string { return "https://a.test:8443/x" }, "", 1, scrape.ErrRedirect},
		{"https to http", "https://a.test:8443/x", 1, func(int) string { return "http://a.test:8443/x" }, "", 1, scrape.ErrRedirect},
	}
	for _, tc := range tests {
		c, net := setup(t, redirectChain(tc.hops, tc.loc), nil)
		t0 := net.now
		p, err := c.Fetch(context.Background(), tc.start)
		if !errors.Is(err, tc.err) || (tc.err == nil && err != nil) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.err)
		}
		if tc.err == nil && (err != nil || p.URL != tc.final) {
			t.Errorf("%s: page %+v, want final URL %s", tc.name, p, tc.final)
		}
		if len(net.calls) != tc.calls {
			t.Errorf("%s: calls = %d, want %d", tc.name, len(net.calls), tc.calls)
		}
		for i, cl := range net.calls {
			if got := cl.at.Sub(t0); got != time.Duration(i)*2*time.Second {
				t.Errorf("%s: hop %d at +%v, want +%ds", tc.name, i, got, 2*i)
			}
		}
	}
}
