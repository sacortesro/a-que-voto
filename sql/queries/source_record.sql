-- name: UpsertSourceRecord :one
INSERT INTO source_record
(source_id, entity_type, external_id, payload, payload_sha256, raw_document_id, first_seen_at, last_seen_at, entity_id)
VALUES ($1, $2, $3, $4, $5, $6, sqlc.arg(seen_at), sqlc.arg(seen_at), $7)
ON CONFLICT (source_id, entity_type, external_id) DO UPDATE
SET payload = EXCLUDED.payload,
    payload_sha256 = EXCLUDED.payload_sha256,
    raw_document_id = EXCLUDED.raw_document_id,
    last_seen_at = GREATEST(source_record.last_seen_at, EXCLUDED.last_seen_at),
    entity_id = COALESCE(EXCLUDED.entity_id, source_record.entity_id)
RETURNING *;

-- name: GetSourceRecordHash :one
-- The numbers are those of a bill payload (ingest.Bill), empty when the source gave none.
SELECT payload_sha256, entity_id,
  COALESCE(payload->>'ChamberNumber', '')::text AS chamber_number,
  COALESCE(payload->>'SenateNumber', '')::text AS senate_number
FROM source_record
WHERE source_id = $1 AND entity_type = $2 AND external_id = $3;

-- name: EntityHasOtherRecord :one
SELECT EXISTS (
  SELECT 1 FROM source_record
  WHERE source_id = sqlc.arg(source_id) AND entity_type = sqlc.arg(entity_type)
    AND entity_id = sqlc.arg(entity_id)::uuid AND external_id <> sqlc.arg(external_id)
);

-- name: GetSourceRecord :one
SELECT * FROM source_record
WHERE source_id = $1 AND entity_type = $2 AND external_id = $3;
