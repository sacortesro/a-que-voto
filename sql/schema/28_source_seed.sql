-- +goose Up
-- +goose StatementBegin

ALTER TABLE source ADD CONSTRAINT source_priority_check CHECK (priority > 0);

SELECT set_config('app.actor_id',
  (SELECT id::text FROM actor WHERE name = 'system:migration'), true);

INSERT INTO source (code, base_url, priority) VALUES
  ('gaceta',          'https://svrpubindc.imprenta.gov.co/senado', 1),
  ('senado',          'https://www.senado.gov.co',                 2),
  ('camara',          'https://www.camara.gov.co',                 3),
  ('congresovisible', 'https://congresovisible.uniandes.edu.co',   4)
ON CONFLICT (code) DO UPDATE SET priority = EXCLUDED.priority;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE source DROP CONSTRAINT source_priority_check;

-- +goose StatementEnd
