-- name: CreatePerson :one
INSERT INTO person (full_name, birth_date, photo_url, social_media, merged_into_id, id_congreso_visible)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: ListPersonsForDetail :many
-- The people of a source whose profile needs a visit: never tried, due, or tried
-- before stale_before. Those never tried come first, then the oldest try.
SELECT p.id, p.name_norm, sr.external_id
FROM source_record sr
JOIN person p ON p.id = sr.entity_id
LEFT JOIN person_detail_check c ON c.person_id = p.id
WHERE sr.source_id = sqlc.arg(source_id) AND sr.entity_type = 'person'
AND p.merged_into_id IS NULL
AND (c.person_id IS NULL OR c.due OR c.checked_at < sqlc.arg(stale_before))
ORDER BY c.checked_at NULLS FIRST, sr.external_id
LIMIT sqlc.arg(max_persons);

-- name: GetPersonDetail :one
-- A value is owned by the source while it is what the last visit found (or still empty).
SELECT p.birth_date, p.social_media, c.birth_date AS seen_birth_date,
  (p.birth_date IS NOT DISTINCT FROM c.birth_date)::boolean AS birth_date_owned,
  (p.social_media = COALESCE(c.social_media, '[]'::jsonb))::boolean AS social_media_owned
FROM person p
LEFT JOIN person_detail_check c ON c.person_id = p.id
WHERE p.id = $1
FOR UPDATE OF p;

-- name: UpdatePersonDetail :exec
UPDATE person
SET birth_date = $1,
    social_media = $2
WHERE id = $3
AND (birth_date IS DISTINCT FROM $1 OR social_media <> $2);

-- name: MarkPersonDetailChecked :exec
INSERT INTO person_detail_check (person_id, checked_at, birth_date, social_media)
VALUES ($1, $2, $3, $4)
ON CONFLICT (person_id) DO UPDATE
SET checked_at = EXCLUDED.checked_at, due = false,
    birth_date = EXCLUDED.birth_date, social_media = EXCLUDED.social_media;

-- name: MarkPersonDetailFailed :exec
INSERT INTO person_detail_check (person_id, checked_at, due)
VALUES ($1, $2, true)
ON CONFLICT (person_id) DO UPDATE SET checked_at = EXCLUDED.checked_at, due = true;

-- name: SetPersonDetailDue :exec
UPDATE person_detail_check SET due = true WHERE person_id = $1;

-- name: GetPersonForWrite :one
-- Also returns a merged person, so the caller can follow merged_into_id.
SELECT * FROM person WHERE id = $1 FOR UPDATE;

-- name: FindPersonsByName :many
-- People with this exact normalized name that the source does not know under another id.
SELECT p.* FROM person p
WHERE btrim(regexp_replace(p.name_norm, '\s+', ' ', 'g')) = sqlc.arg(name)::text
AND p.merged_into_id IS NULL
AND NOT EXISTS (
  SELECT 1 FROM source_record sr
  WHERE sr.source_id = sqlc.arg(source_id) AND sr.entity_type = 'person'
    AND sr.entity_id = p.id AND sr.external_id <> sqlc.arg(external_id))
ORDER BY p.id;

-- name: UpdatePersonFromSource :exec
UPDATE person
SET full_name = $2, photo_url = $3, id_congreso_visible = $4
WHERE id = $1
AND (full_name, photo_url, id_congreso_visible) IS DISTINCT FROM ($2, $3, $4);

-- name: GetPersonIDByName :one
SELECT id  
FROM person
WHERE name_norm = lower(immutable_unaccent(@name::text))
AND merged_into_id IS NULL;

-- name: ListPersons :many
SELECT *
FROM person
WHERE merged_into_id IS NULL
ORDER BY name_norm, id
LIMIT $1
OFFSET $2;

-- name: GetPersonByID :one
SELECT *
FROM person
WHERE id = $1
AND merged_into_id IS NULL;

-- name: UpdatePerson :one
UPDATE person
SET full_name = $2,
    birth_date = $3,
    photo_url = $4,
    social_media = $5,
    id_congreso_visible = $6
WHERE id = $1
AND merged_into_id IS NULL
RETURNING *;
