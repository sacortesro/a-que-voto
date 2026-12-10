-- +goose Up
-- +goose StatementBegin

ALTER TABLE bill_author DROP CONSTRAINT bill_author_pkey;

ALTER TABLE bill_author
  ADD COLUMN id uuid NOT NULL DEFAULT uuidv7(),
  ADD CONSTRAINT bill_author_pkey PRIMARY KEY (id),
  ALTER COLUMN person_id DROP NOT NULL,
  ADD COLUMN raw_name text NOT NULL,
  ADD CONSTRAINT bill_author_raw_name_check CHECK (raw_name ~ '\S'),
  ADD COLUMN raw_name_norm text NOT NULL,
  ADD CONSTRAINT bill_author_raw_name_norm_check CHECK (raw_name_norm ~ '\S'),
  ADD CONSTRAINT bill_author_raw_name_uq UNIQUE (bill_id, raw_name_norm, role);

CREATE UNIQUE INDEX bill_author_person_uq ON bill_author (bill_id, person_id, role)
  WHERE person_id IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX bill_author_person_uq;

ALTER TABLE bill_author
  DROP CONSTRAINT bill_author_raw_name_uq,
  DROP CONSTRAINT bill_author_raw_name_norm_check,
  DROP COLUMN raw_name_norm,
  DROP CONSTRAINT bill_author_raw_name_check,
  DROP COLUMN raw_name,
  DROP COLUMN id;

ALTER TABLE bill_author ADD CONSTRAINT bill_author_pkey PRIMARY KEY (bill_id, person_id, role);

-- +goose StatementEnd
