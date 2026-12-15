package main

import (
	"context"
	"time"
)

// closeReserve is the time kept back from Lambda's limit to close the fetch_run.
// At the limit Lambda kills the process, which would leave the run `running`.
// The function's timeout must be well above it.
const closeReserve = 15 * time.Second

// lambdaHandler runs the job named by the event, e.g. {"job":"congreso_visible_bills","rows":30}.
// It returns the job's error, so Lambda counts the invocation as failed.
func lambdaHandler(run func(context.Context, jobRequest) error) func(context.Context, jobRequest) error {
	return func(ctx context.Context, req jobRequest) error {
		if limit, ok := ctx.Deadline(); ok {
			var cancel context.CancelFunc
			ctx, cancel = context.WithDeadline(ctx, limit.Add(-closeReserve))
			defer cancel()
		}
		return run(ctx, req)
	}
}
