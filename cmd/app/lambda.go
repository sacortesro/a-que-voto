package main

import (
	"net/http"

	"github.com/go-chi/chi/v5/middleware"
)

// lambdaHandler answers 500 when h panics. net/http does that by itself, but
// lambdaurl runs h in its own goroutine, where a panic would end the process.
func lambdaHandler(h http.Handler) http.Handler {
	return middleware.Recoverer(h)
}
