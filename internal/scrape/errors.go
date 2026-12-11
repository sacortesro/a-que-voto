package scrape

import (
	"errors"
	"fmt"
)

var (
	ErrNoContact    = errors.New("scrape: contact URL must be an absolute http(s) URL")
	ErrRedirect     = errors.New("scrape: redirect refused")
	ErrInvalidURL   = errors.New("scrape: invalid URL")
	ErrBodyTooLarge = errors.New("scrape: response body exceeds limit")
)

// StatusError is a final non-2xx response.
type StatusError struct {
	Code int
	URL  string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("scrape: %s returned status %d", e.URL, e.Code)
}
