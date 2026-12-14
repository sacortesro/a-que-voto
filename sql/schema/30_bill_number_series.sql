-- +goose Up
-- +goose StatementBegin

DROP INDEX bill_chamber_number_uq;
DROP INDEX bill_senate_number_uq;
CREATE UNIQUE INDEX bill_chamber_number_uq
  ON bill (chamber_number, term_id, (kind = 'acto_legislativo'))
  WHERE chamber_number IS NOT NULL;
CREATE UNIQUE INDEX bill_senate_number_uq
  ON bill (senate_number, term_id, (kind = 'acto_legislativo'))
  WHERE senate_number IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX bill_senate_number_uq;
DROP INDEX bill_chamber_number_uq;
CREATE UNIQUE INDEX bill_chamber_number_uq ON bill (chamber_number, term_id)
  WHERE chamber_number IS NOT NULL;
CREATE UNIQUE INDEX bill_senate_number_uq ON bill (senate_number, term_id)
  WHERE senate_number IS NOT NULL;

-- +goose StatementEnd
