-- name: UpsertBillDocument :one
INSERT INTO bill_document
(bill_id, kind, url, gazette_number, published_at, raw_document_id)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (bill_id, kind, url) DO UPDATE
SET gazette_number = COALESCE(EXCLUDED.gazette_number, bill_document.gazette_number),
    published_at = COALESCE(EXCLUDED.published_at, bill_document.published_at),
    raw_document_id = EXCLUDED.raw_document_id
RETURNING *;

-- name: ListBillDocuments :many
SELECT * FROM bill_document
WHERE bill_id = $1
ORDER BY published_at NULLS LAST, created_at, id;

-- name: DeleteStaleBillDocuments :exec
-- Deletes the documents one source gave a bill, except the "kind|url" keys to keep.
DELETE FROM bill_document d
USING raw_document r
WHERE r.id = d.raw_document_id AND r.source_id = sqlc.arg(source_id) AND d.bill_id = sqlc.arg(bill_id)
  AND d.kind || '|' || d.url <> ALL (sqlc.arg(keep)::text[]);
