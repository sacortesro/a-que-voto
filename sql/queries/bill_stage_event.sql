-- name: CreateBillStageEvent :execrows
INSERT INTO bill_stage_event
(bill_id, stage, result, occurred_at, committee_id, source_id, raw_document_id)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT DO NOTHING;

-- name: ListBillStageEvents :many
SELECT * FROM bill_stage_event
WHERE bill_id = $1
ORDER BY occurred_at, created_at, id;
