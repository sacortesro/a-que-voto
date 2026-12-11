package scrape

import (
	"bytes"
	"errors"
)

// ErrNoNextData means the page has no complete __NEXT_DATA__ script.
var ErrNoNextData = errors.New("scrape: __NEXT_DATA__ not found")

// ExtractNextData returns the JSON inside the page's __NEXT_DATA__ script tag.
func ExtractNextData(page []byte) ([]byte, error) {
	_, rest, ok := bytes.Cut(page, []byte(`<script id="__NEXT_DATA__"`))
	if !ok {
		return nil, ErrNoNextData
	}
	_, rest, ok = bytes.Cut(rest, []byte(">"))
	if !ok {
		return nil, ErrNoNextData
	}
	data, _, ok := bytes.Cut(rest, []byte("</script>"))
	if !ok {
		return nil, ErrNoNextData
	}
	return data, nil
}
