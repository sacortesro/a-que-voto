package scrape

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// RobotsFetcher wraps a Client and fails closed: any robots.txt that exists or cannot be read blocks the host.
type RobotsFetcher struct {
	c     *Client
	mu    sync.Mutex
	hosts map[string]error
}

// NewRobotsFetcher wraps c.
func NewRobotsFetcher(c *Client) *RobotsFetcher {
	return &RobotsFetcher{c: c, hosts: map[string]error{}}
}

// Fetch checks robots.txt for the host (once, cached), then fetches rawURL.
func (f *RobotsFetcher) Fetch(ctx context.Context, rawURL string) (*Page, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, ErrInvalidURL
	}
	if err := f.check(ctx, u); err != nil {
		return nil, err
	}
	return f.c.Fetch(ctx, rawURL)
}

func (f *RobotsFetcher) check(ctx context.Context, u *url.URL) error {
	key := u.Scheme + "://" + strings.ToLower(u.Host)
	f.mu.Lock()
	defer f.mu.Unlock()
	if err, ok := f.hosts[key]; ok {
		return err
	}
	_, err := f.c.Fetch(ctx, key+"/robots.txt")
	var se *StatusError
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err == nil:
		err = ErrRobotsPresent
	case errors.As(err, &se) && se.Code >= 400 && se.Code < 500 && se.Code != http.StatusTooManyRequests:
		err = nil
	default:
		err = ErrRobotsUnavailable
	}
	f.hosts[key] = err
	return err
}
