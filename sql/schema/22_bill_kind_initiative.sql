-- +goose Up
-- +goose StatementBegin

ALTER TABLE bill
  DROP CONSTRAINT bill_tipo_check,
  DROP CONSTRAINT bill_iniciativa_check,
  ADD CONSTRAINT bill_kind_check
    CHECK (kind IN ('ley','acto_legislativo','ley_estatutaria','ley_organica')),
  ADD CONSTRAINT bill_initiative_check
    CHECK (initiative IN ('legislativa','gubernamental','popular','institucional','mixta')),
  ALTER COLUMN initiative DROP NOT NULL,
  DROP COLUMN topic;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

-- Fails loudly if rows use the new values or a NULL initiative.
ALTER TABLE bill
  ADD COLUMN topic text,
  ALTER COLUMN initiative SET NOT NULL,
  DROP CONSTRAINT bill_initiative_check,
  DROP CONSTRAINT bill_kind_check,
  ADD CONSTRAINT bill_tipo_check
    CHECK (kind IN ('ley','acto_legislativo','ley_estatutaria')),
  ADD CONSTRAINT bill_iniciativa_check
    CHECK (initiative IN ('legislativa','gubernamental','popular'));

-- +goose StatementEnd
