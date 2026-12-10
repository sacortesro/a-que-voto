-- name: CreateRun :one
INSERT INTO fetch_run 
(job, source_id, started_at, finished_at, status, items_seen, error)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;
-- name: UpdateRun :one
UPDATE fetch_run
SET finished_at = sqlc.arg(finished_at),
    status = sqlc.arg(status),
    items_seen = sqlc.arg(items_seen),
    items_created = sqlc.arg(items_created),
    items_updated = sqlc.arg(items_updated),
    items_failed = sqlc.arg(items_failed),
    error = sqlc.arg(error)
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: FailStaleRuns :execrows
UPDATE fetch_run
SET status = 'failed',
    finished_at = now(),
    error = 'stale: no run finished it'
WHERE job = sqlc.arg(job)
  AND status = 'running'
  AND started_at < sqlc.arg(started_before);

-- name: CreateFetchRunError :exec
INSERT INTO fetch_run_error (fetch_run_id, source_id, item_ref, message, occurred_at)
VALUES ($1, $2, $3, $4, $5);
