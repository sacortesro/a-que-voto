-- name: CreatePerson :one
INSERT INTO person (full_name, birth_date, photo_url, social_media, merged_into_id, id_congreso_visible)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: ListPersonsForDetail :many
-- The people whose profile was tried longest ago; those never tried come first.
SELECT p.id, p.name_norm, p.id_congreso_visible
FROM person p
LEFT JOIN person_detail_check c ON c.person_id = p.id
WHERE p.merged_into_id IS NULL
AND p.id_congreso_visible IS NOT NULL
ORDER BY c.checked_at NULLS FIRST, p.id_congreso_visible
LIMIT $1;

-- name: MarkPersonDetailChecked :exec
INSERT INTO person_detail_check (person_id, checked_at)
VALUES ($1, $2)
ON CONFLICT (person_id) DO UPDATE SET checked_at = EXCLUDED.checked_at;

-- name: UpdatePersonDetail :one
UPDATE person
SET birth_date = $1,
    social_media = $2
WHERE id = $3
RETURNING *;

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
