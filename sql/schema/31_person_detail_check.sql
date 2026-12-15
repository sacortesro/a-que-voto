-- +goose Up
-- +goose StatementBegin

-- When the detail job last tried each person's profile, whether it worked or not.
-- The job takes the people it has not tried for longest. This is kept out of
-- person, so a failed try does not look like a change to the person.
CREATE TABLE person_detail_check (
  person_id   uuid PRIMARY KEY REFERENCES person ON DELETE CASCADE,
  checked_at  timestamptz NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  created_by  uuid NOT NULL DEFAULT app_actor() REFERENCES actor,
  updated_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  uuid NOT NULL DEFAULT app_actor() REFERENCES actor
);

CREATE TRIGGER person_detail_check_audit BEFORE UPDATE ON person_detail_check
  FOR EACH ROW EXECUTE FUNCTION audit_on_update();

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE person_detail_check;

-- +goose StatementEnd
