-- +goose Up
-- +goose StatementBegin

ALTER TABLE fetch_run
  ADD COLUMN items_created int CHECK (items_created >= 0),
  ADD COLUMN items_updated int CHECK (items_updated >= 0),
  ADD COLUMN items_failed  int CHECK (items_failed >= 0),
  DROP COLUMN items_changed;

CREATE TABLE fetch_run_error (
  id           uuid PRIMARY KEY DEFAULT uuidv7(),
  fetch_run_id uuid NOT NULL REFERENCES fetch_run,
  source_id    smallint NOT NULL REFERENCES source,
  item_ref     text,
  message      text NOT NULL CHECK (message ~ '\S'),
  occurred_at  timestamptz NOT NULL DEFAULT now(),
  created_at   timestamptz NOT NULL DEFAULT now(),
  created_by   uuid NOT NULL DEFAULT app_actor() REFERENCES actor
);

CREATE TRIGGER fetch_run_error_no_update BEFORE UPDATE ON fetch_run_error
  FOR EACH ROW EXECUTE FUNCTION forbid_update();

CREATE INDEX fetch_run_error_run_source_idx ON fetch_run_error (fetch_run_id, source_id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM fetch_run_error)
     OR EXISTS (SELECT 1 FROM fetch_run
                WHERE items_created IS NOT NULL
                   OR items_updated IS NOT NULL
                   OR items_failed IS NOT NULL) THEN
    RAISE EXCEPTION 'fetch_run log data exists; down of migration 27 would delete it';
  END IF;
END $$;

DROP TABLE fetch_run_error;

ALTER TABLE fetch_run
  DROP COLUMN items_failed,
  DROP COLUMN items_updated,
  DROP COLUMN items_created,
  ADD COLUMN items_changed int CHECK (items_changed >= 0);

-- +goose StatementEnd
