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

-- due: visit the profile on the next run whatever its age, because the last try
-- failed or the person's entry in the list changed.
-- birth_date and social_media: what the profile said, to tell it from a manual edit.
ALTER TABLE person_detail_check
  ADD COLUMN due boolean NOT NULL DEFAULT false,
  ADD COLUMN birth_date date,
  ADD COLUMN social_media jsonb;

-- People last written by the detail job are already checked.
INSERT INTO person_detail_check (person_id, checked_at, birth_date, social_media)
SELECT p.id, p.updated_at, p.birth_date, p.social_media
FROM person p
JOIN actor a ON a.id = p.updated_by AND a.name = 'job:scrape-detail-person'
WHERE p.merged_into_id IS NULL
ON CONFLICT (person_id) DO UPDATE
SET birth_date = EXCLUDED.birth_date, social_media = EXCLUDED.social_media;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE person_detail_check DROP COLUMN due, DROP COLUMN birth_date, DROP COLUMN social_media;
DELETE FROM source_record WHERE entity_type = 'person';

-- +goose StatementEnd
