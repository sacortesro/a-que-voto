-- +goose Up
-- +goose StatementBegin

-- A document is a reference to a URL captured in a raw document. Both columns
-- fail loudly if bill_document already holds rows.
ALTER TABLE bill_document
  ALTER COLUMN raw_document_id SET NOT NULL,
  ADD COLUMN url text NOT NULL,
  ADD CONSTRAINT bill_document_reference_uq UNIQUE (bill_id, kind, url);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE bill_document
  DROP CONSTRAINT bill_document_reference_uq,
  DROP COLUMN url,
  ALTER COLUMN raw_document_id DROP NOT NULL;

-- +goose StatementEnd
