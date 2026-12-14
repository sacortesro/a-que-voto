-- name: CreateBillAuthor :execrows
INSERT INTO bill_author
(bill_id, person_id, role, raw_name, raw_name_norm, raw_document_id)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT DO NOTHING;

-- name: ListBillAuthors :many
SELECT * FROM bill_author
WHERE bill_id = $1
ORDER BY created_at, id;

-- name: DeleteStaleBillAuthors :exec
-- Deletes the authors one source gave a bill, except the normalized names to keep.
DELETE FROM bill_author a
USING raw_document r
WHERE r.id = a.raw_document_id AND r.source_id = sqlc.arg(source_id) AND a.bill_id = sqlc.arg(bill_id)
  AND a.raw_name_norm <> ALL (sqlc.arg(keep)::text[]);
