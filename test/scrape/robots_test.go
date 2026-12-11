package scrape_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sacortesro/a-que-voto/internal/scrape"
)

func robotsSite(robots func() (*http.Response, error)) func(int, *http.Request) (*http.Response, error) {
	return func(_ int, r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/robots.txt" {
			return robots()
		}
		return resp(200, "page"), nil
	}
}

func robotsStatus(code int) func() (*http.Response, error) {
	return func() (*http.Response, error) { return resp(code, ""), nil }
}

func (f *fakeNet) pages() (n int) {
	return len(f.calls) - f.robots()
}

func (f *fakeNet) robots() (n int) {
	for _, c := range f.calls {
		if strings.HasSuffix(c.path, "/robots.txt") {
			n++
		}
	}
	return n
}

func TestRobotsPresentBlocksHost(t *testing.T) {
	c, net := setup(t, robotsSite(robotsStatus(200)), nil)
	f := scrape.NewRobotsFetcher(c)
	for _, u := range []string{"https://a.test/1", "https://a.test/2"} {
		if _, err := f.Fetch(context.Background(), u); !errors.Is(err, scrape.ErrRobotsPresent) {
			t.Fatalf("%s: err = %v, want ErrRobotsPresent", u, err)
		}
	}
	if net.pages() != 0 || net.robots() != 1 {
		t.Errorf("pages = %d robots = %d, want 0 and 1", net.pages(), net.robots())
	}
}

func TestRobotsCachedPerHost(t *testing.T) {
	c, net := setup(t, robotsSite(robotsStatus(404)), nil)
	f := scrape.NewRobotsFetcher(c)
	for _, u := range []string{"https://a.test/1", "https://a.test/2", "https://a.test/3", "https://b.test/1"} {
		if _, err := f.Fetch(context.Background(), u); err != nil {
			t.Fatal(err)
		}
	}
	if net.robots() != 2 || net.pages() != 4 {
		t.Errorf("robots = %d pages = %d, want 2 and 4", net.robots(), net.pages())
	}
	if net.calls[0].path != "/robots.txt" || net.calls[0].ua == "" {
		t.Errorf("first call = %+v, want robots.txt with User-Agent", net.calls[0])
	}
	if got := net.calls[1].at.Sub(net.calls[0].at); got != 2*time.Second {
		t.Errorf("robots to page gap = %v, want 2s", got)
	}
}

func TestRobotsClientErrorsAllow(t *testing.T) {
	for _, code := range []int{404, 403, 410} {
		c, _ := setup(t, robotsSite(robotsStatus(code)), nil)
		if _, err := scrape.NewRobotsFetcher(c).Fetch(context.Background(), "https://a.test/x"); err != nil {
			t.Errorf("robots %d: err = %v, want nil", code, err)
		}
	}
}

func TestRobotsFailsClosed(t *testing.T) {
	for name, robots := range map[string]func() (*http.Response, error){
		"503":     robotsStatus(503),
		"429":     robotsStatus(429),
		"network": func() (*http.Response, error) { return nil, errors.New("connection reset") },
	} {
		c, net := setup(t, robotsSite(robots), nil)
		f := scrape.NewRobotsFetcher(c)
		for range 2 {
			if _, err := f.Fetch(context.Background(), "https://a.test/x"); !errors.Is(err, scrape.ErrRobotsUnavailable) {
				t.Fatalf("%s: err = %v, want ErrRobotsUnavailable", name, err)
			}
		}
		if net.pages() != 0 || net.robots() != 4 {
			t.Errorf("%s: pages = %d robots = %d, want 0 and 4 (one retried fetch, cached)", name, net.pages(), net.robots())
		}
	}
}

func TestRobotsCancelIsNotCached(t *testing.T) {
	c, _ := setup(t, robotsSite(robotsStatus(404)), nil)
	f := scrape.NewRobotsFetcher(c)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.Fetch(ctx, "https://a.test/x"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if _, err := f.Fetch(context.Background(), "https://a.test/x"); err != nil {
		t.Fatalf("after cancel: err = %v, want nil", err)
	}
}
