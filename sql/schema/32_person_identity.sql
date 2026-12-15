-- +goose Up
-- +goose StatementBegin

SELECT set_config('app.actor_id',
  (SELECT id::text FROM actor WHERE name = 'system:migration'), true);

-- Who a person is in each source now lives in source_record, like bills.
-- person.id_congreso_visible stays as a visible copy and identifies nobody.
-- It fails if two people share an id: merge them first.
-- A record needs a stored page: the latest list is used. Without one nobody is linked
-- here, and the list jobs link people by name.
INSERT INTO source_record
  (source_id, entity_type, external_id, payload, payload_sha256, raw_document_id, first_seen_at, last_seen_at, entity_id)
SELECT s.id, 'person', p.id_congreso_visible::text, v.payload, sha256(convert_to(v.payload::text, 'UTF8')),
       r.id, p.created_at, p.created_at, p.id
FROM person p
JOIN source s ON s.code = 'congresovisible'
CROSS JOIN LATERAL (
  SELECT id FROM raw_document
  WHERE source_id = s.id AND url LIKE '%/congresistas/?%'
  ORDER BY fetched_at DESC LIMIT 1) r
CROSS JOIN LATERAL (SELECT jsonb_build_object(
  'ExternalID', p.id_congreso_visible::text,
  'FullName', p.full_name,
  'PhotoURL', COALESCE(p.photo_url, '')) AS payload) v
WHERE p.id_congreso_visible IS NOT NULL AND p.merged_into_id IS NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DELETE FROM source_record WHERE entity_type = 'person';

-- +goose StatementEnd
