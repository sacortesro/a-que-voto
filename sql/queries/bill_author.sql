-- name: CreateBillAuthor :execrows
INSERT INTO bill_author
(bill_id, person_id, role, raw_name, raw_name_norm, raw_document_id)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT DO NOTHING;

-- name: ListBillAuthors :many
SELECT * FROM bill_author
WHERE bill_id = $1
ORDER BY created_at, id;
