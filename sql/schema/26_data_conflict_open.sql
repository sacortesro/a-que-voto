-- +goose Up
-- +goose StatementBegin

DROP INDEX data_conflict_open_uq;

CREATE UNIQUE INDEX data_conflict_open_uq ON data_conflict (entity_type, entity_id, field)
  WHERE status = 'open';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX data_conflict_open_uq;

CREATE UNIQUE INDEX data_conflict_open_uq ON data_conflict (entity_type, entity_id, field);

-- +goose StatementEnd
