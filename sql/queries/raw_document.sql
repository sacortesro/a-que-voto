-- name: CreateRawDocument :one
INSERT INTO raw_document
(source_id, url, content_sha256, content_type, fetched_at, fetch_run_id)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetLatestRawDocumentHash :one
SELECT content_sha256  
  FROM raw_document
 WHERE source_id = $1
 AND url = $2
 ORDER BY fetched_at DESC
 LIMIT 1;

-- name: ListRawDocumentsBySource :many
SELECT *
FROM raw_document
WHERE source_id = $1
ORDER BY fetched_at DESC
LIMIT 20;

-- name: GetOrCreateRawDocument :one
WITH ins AS (
  INSERT INTO raw_document
  (source_id, url, content_sha256, content_type, fetched_at, fetch_run_id)
  VALUES ($1, $2, $3, $4, $5, $6)
  ON CONFLICT DO NOTHING
  RETURNING *
)
SELECT * FROM ins
UNION ALL
SELECT * FROM raw_document
WHERE source_id = $1 AND url = $2 AND content_sha256 = $3
LIMIT 1;
