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

-- name: SetBillStageFromEvents :exec
-- Sets the current stage to that of the newest stored event, whichever source gave it. On the same
-- day the later stage of the process wins. Without dated events the stage stays as it is.
UPDATE bill b
SET current_stage = e.stage
FROM (
  SELECT ev.stage FROM bill_stage_event ev
  JOIN stage s ON s.slug = ev.stage
  WHERE ev.bill_id = sqlc.arg(id) AND ev.occurred_at IS NOT NULL
  ORDER BY ev.occurred_at DESC, s.sort_order DESC
  LIMIT 1
) e
WHERE b.id = sqlc.arg(id) AND b.current_stage <> e.stage;
