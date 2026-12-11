package scrape

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	baseBackoff   = 2 * time.Second
	maxBackoff    = 30 * time.Second
	maxRetryAfter = 5 * time.Minute
)

func retryable(err error) bool {
	var se *StatusError
	if errors.As(err, &se) {
		return se.Code == http.StatusTooManyRequests || se.Code >= 500 && se.Code != 501 && se.Code != 505
	}
	return !errors.Is(err, ErrBodyTooLarge) && !errors.Is(err, ErrInvalidURL) && !errors.Is(err, ErrRedirect) &&
		!errors.Is(err, ErrRobotsPresent) && !errors.Is(err, ErrRobotsUnavailable)
}

func backoff(n int) time.Duration { return min(baseBackoff<<min(n, 5), maxBackoff) }

func jitter(d time.Duration, r float64) time.Duration { return d + time.Duration(r*float64(d)/2) }

func parseRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if secs, err := strconv.Atoi(v); err == nil && secs >= 0 {
		return time.Duration(min(secs, int(maxRetryAfter/time.Second)+1)) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(t.Sub(now), 0)
	}
	return 0
}
