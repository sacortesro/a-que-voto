-- +goose Up
-- +goose StatementBegin

ALTER TABLE bill ALTER COLUMN term_id SET NOT NULL;

DROP INDEX bill_chamber_number_uq;
DROP INDEX bill_senate_number_uq;
CREATE UNIQUE INDEX bill_chamber_number_uq ON bill (chamber_number, term_id)
  WHERE chamber_number IS NOT NULL;
CREATE UNIQUE INDEX bill_senate_number_uq ON bill (senate_number, term_id)
  WHERE senate_number IS NOT NULL;

ALTER TABLE bill
  ADD CONSTRAINT bill_has_number_check
    CHECK (chamber_number IS NOT NULL OR senate_number IS NOT NULL),
  ADD CONSTRAINT bill_chamber_number_format_check
    CHECK (chamber_number ~ '^[1-9][0-9]*/[0-9]{4}C$'),
  ADD CONSTRAINT bill_senate_number_format_check
    CHECK (senate_number ~ '^[1-9][0-9]*/[0-9]{4}S$');

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE bill
  DROP CONSTRAINT bill_senate_number_format_check,
  DROP CONSTRAINT bill_chamber_number_format_check,
  DROP CONSTRAINT bill_has_number_check;

-- Fails loudly if one number now exists in several terms.
DROP INDEX bill_senate_number_uq;
DROP INDEX bill_chamber_number_uq;
CREATE UNIQUE INDEX bill_chamber_number_uq ON bill (chamber_number)
  WHERE chamber_number IS NOT NULL;
CREATE UNIQUE INDEX bill_senate_number_uq ON bill (senate_number)
  WHERE senate_number IS NOT NULL;

ALTER TABLE bill ALTER COLUMN term_id DROP NOT NULL;

-- +goose StatementEnd
