package scrape_test

import (
	"errors"
	"testing"

	"github.com/sacortesro/a-que-voto/internal/scrape"
)

func TestExtractNextData(t *testing.T) {
	html := `<html><script id="x">no</script><script id="__NEXT_DATA__" type="application/json">{"a":"</b>"}</script></html>`
	got, err := scrape.ExtractNextData([]byte(html))
	if err != nil || string(got) != `{"a":"</b>"}` {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestExtractNextDataMissing(t *testing.T) {
	for _, html := range []string{``, `<html></html>`, `<script id="__NEXT_DATA__">{"a":1}`} {
		if _, err := scrape.ExtractNextData([]byte(html)); !errors.Is(err, scrape.ErrNoNextData) {
			t.Errorf("%q: err = %v", html, err)
		}
	}
}
