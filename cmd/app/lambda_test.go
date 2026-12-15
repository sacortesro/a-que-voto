package main

import (
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambdaurl"
	"github.com/sacortesro/a-que-voto/cmd/app/controllers"
	"github.com/sacortesro/a-que-voto/cmd/app/routers"
	"github.com/sacortesro/a-que-voto/internal/auth"
)

func invoke(t *testing.T, h http.Handler, path string) int {
	t.Helper()
	req := &events.LambdaFunctionURLRequest{RawPath: path}
	req.RequestContext.DomainName = "example.lambda-url.sa-east-1.on.aws"
	req.RequestContext.HTTP.Method = http.MethodGet
	res, err := lambdaurl.Wrap(lambdaHandler(h))(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, res.Body); err != nil {
		t.Fatal(err)
	}
	return res.StatusCode
}

func TestLambdaServesRouter(t *testing.T) {
	router := routers.GetRouter(&controllers.APIConfig{}, auth.Fixed(auth.Actor{}))
	if got := invoke(t, router, "/v1/healthz"); got != http.StatusOK {
		t.Errorf("healthz = %d, want 200", got)
	}
	if got := invoke(t, router, "/v1/nope"); got != http.StatusNotFound {
		t.Errorf("unknown route = %d, want 404", got)
	}
}

// net/http recovers a panicking handler; lambdaurl does not, so one panic would end the process.
func TestLambdaRecoversPanic(t *testing.T) {
	h := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })
	if got := invoke(t, h, "/"); got != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", got)
	}
}
