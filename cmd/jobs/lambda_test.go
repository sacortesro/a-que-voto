package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestLambdaHandler(t *testing.T) {
	failed := errors.New("job failed")
	var got jobRequest
	var jobCtx context.Context
	handle := lambdaHandler(func(ctx context.Context, req jobRequest) error {
		jobCtx, got = ctx, req
		return failed
	})

	var req jobRequest
	if err := json.Unmarshal([]byte(`{"job":"congreso_visible_bills","page":2,"rows":30}`), &req); err != nil {
		t.Fatal(err)
	}
	limit := time.Now().Add(15 * time.Minute)
	ctx, cancel := context.WithDeadline(context.Background(), limit)
	defer cancel()

	if err := handle(ctx, req); !errors.Is(err, failed) {
		t.Fatalf("err = %v, want the job's error, so Lambda counts a failure", err)
	}
	if want := (jobRequest{Job: "congreso_visible_bills", Page: 2, Rows: 30}); got != want {
		t.Fatalf("request = %+v, want %+v", got, want)
	}
	if d, ok := jobCtx.Deadline(); !ok || !d.Equal(limit.Add(-closeReserve)) {
		t.Fatalf("job deadline = %v, want %v before the Lambda limit", d, closeReserve)
	}
}
