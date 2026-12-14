-- name: CreateBill :one
INSERT INTO bill
(title, chamber_number, senate_number, kind, initiative, origin_chamber, filed_at,
 current_stage, current_result, term_id, legislature_filing_id, raw_document_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING *;

-- name: GetBillByID :one
SELECT * FROM bill WHERE id = $1;

-- name: GetBillByChamberNumber :one
SELECT * FROM bill
WHERE chamber_number = sqlc.arg(number)::text AND term_id = sqlc.arg(term_id)
  AND (kind = 'acto_legislativo') = (sqlc.arg(kind)::text = 'acto_legislativo');

-- name: GetBillBySenateNumber :one
SELECT * FROM bill
WHERE senate_number = sqlc.arg(number)::text AND term_id = sqlc.arg(term_id)
  AND (kind = 'acto_legislativo') = (sqlc.arg(kind)::text = 'acto_legislativo');

-- name: UpdateBill :one
UPDATE bill
SET title = sqlc.arg(title),
    chamber_number = sqlc.arg(chamber_number),
    senate_number = sqlc.arg(senate_number),
    kind = sqlc.arg(kind),
    initiative = sqlc.arg(initiative),
    origin_chamber = sqlc.arg(origin_chamber),
    filed_at = sqlc.arg(filed_at),
    current_stage = sqlc.arg(current_stage),
    current_result = sqlc.arg(current_result),
    legislature_filing_id = sqlc.arg(legislature_filing_id),
    raw_document_id = sqlc.arg(raw_document_id)
WHERE id = sqlc.arg(id)
RETURNING *;
