package scrape

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"
)

const minInterval = 2 * time.Second

type limiter struct {
	mu       sync.Mutex
	next     map[string]time.Time
	interval map[string]time.Duration
	def      time.Duration
	now      func() time.Time
	sleep    func(context.Context, time.Duration) error
}

func (l *limiter) wait(ctx context.Context, host string) error {
	l.mu.Lock()
	now := l.now()
	at := l.next[host]
	if at.Before(now) {
		at = now
	}
	l.next[host] = at.Add(max(l.interval[host], l.def))
	l.mu.Unlock()
	if d := at.Sub(now); d > 0 {
		return l.sleep(ctx, d)
	}
	return nil
}

type politeTransport struct {
	base http.RoundTripper
	ua   string
	lim  *limiter
}

func (t *politeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := t.lim.wait(r.Context(), strings.ToLower(r.URL.Hostname())); err != nil {
		return nil, err
	}
	r = r.Clone(r.Context())
	r.Header.Set("User-Agent", t.ua)
	return t.base.RoundTrip(r)
}
