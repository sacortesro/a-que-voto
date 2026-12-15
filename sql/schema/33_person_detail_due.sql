-- +goose Up
-- +goose StatementBegin

SELECT set_config('app.actor_id',
  (SELECT id::text FROM actor WHERE name = 'system:migration'), true);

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

-- +goose StatementEnd
