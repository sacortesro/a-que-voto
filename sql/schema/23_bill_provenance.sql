-- +goose Up
-- +goose StatementBegin

-- Every bill fact points at the raw document it came from. Adding a NOT NULL
-- column fails loudly if any of these tables already holds rows.
ALTER TABLE raw_document
  ADD CONSTRAINT raw_document_id_source_uq UNIQUE (id, source_id);

ALTER TABLE bill
  ADD COLUMN raw_document_id uuid NOT NULL REFERENCES raw_document;
ALTER TABLE bill_author
  ADD COLUMN raw_document_id uuid NOT NULL REFERENCES raw_document;
ALTER TABLE bill_rapporteur
  ADD COLUMN raw_document_id uuid NOT NULL REFERENCES raw_document;
ALTER TABLE bill_relation
  ADD COLUMN raw_document_id uuid NOT NULL REFERENCES raw_document;

-- A stage event names its source, and the raw document must belong to it.
ALTER TABLE bill_stage_event
  ADD COLUMN raw_document_id uuid NOT NULL,
  ALTER COLUMN source_id SET NOT NULL,
  ALTER COLUMN occurred_at SET NOT NULL,
  ADD CONSTRAINT bill_stage_event_raw_document_source_fkey
    FOREIGN KEY (raw_document_id, source_id) REFERENCES raw_document (id, source_id),
  DROP CONSTRAINT bill_stage_event_bill_id_stage_result_occurred_at_key,
  ADD CONSTRAINT bill_stage_event_source_uq
    UNIQUE NULLS NOT DISTINCT (bill_id, stage, result, occurred_at, source_id);

CREATE INDEX ON bill_stage_event (raw_document_id);

-- source_record: same drift guard as stage events.
ALTER TABLE source_record
  ALTER COLUMN raw_document_id SET NOT NULL,
  DROP CONSTRAINT source_record_raw_document_id_fkey,
  ADD CONSTRAINT source_record_raw_document_source_fkey
    FOREIGN KEY (raw_document_id, source_id) REFERENCES raw_document (id, source_id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

-- Never deletes rows. Fails loudly if two sources recorded the same event.
ALTER TABLE source_record
  DROP CONSTRAINT source_record_raw_document_source_fkey,
  ADD CONSTRAINT source_record_raw_document_id_fkey
    FOREIGN KEY (raw_document_id) REFERENCES raw_document,
  ALTER COLUMN raw_document_id DROP NOT NULL;

DROP INDEX bill_stage_event_raw_document_id_idx;

ALTER TABLE bill_stage_event
  DROP CONSTRAINT bill_stage_event_source_uq,
  ADD CONSTRAINT bill_stage_event_bill_id_stage_result_occurred_at_key
    UNIQUE NULLS NOT DISTINCT (bill_id, stage, result, occurred_at),
  DROP CONSTRAINT bill_stage_event_raw_document_source_fkey,
  ALTER COLUMN occurred_at DROP NOT NULL,
  ALTER COLUMN source_id DROP NOT NULL,
  DROP COLUMN raw_document_id;

ALTER TABLE bill_relation DROP COLUMN raw_document_id;
ALTER TABLE bill_rapporteur DROP COLUMN raw_document_id;
ALTER TABLE bill_author DROP COLUMN raw_document_id;
ALTER TABLE bill DROP COLUMN raw_document_id;

ALTER TABLE raw_document DROP CONSTRAINT raw_document_id_source_uq;

-- +goose StatementEnd
