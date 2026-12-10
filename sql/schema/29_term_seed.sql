-- +goose Up
-- +goose StatementBegin

SELECT set_config('app.actor_id',
  (SELECT id::text FROM actor WHERE name = 'system:migration'), true);

INSERT INTO term (label, start_date, end_date)
SELECT '2026 - 2030', DATE '2026-07-20', DATE '2030-07-19'
WHERE NOT EXISTS (
  SELECT 1 FROM term
  WHERE daterange(start_date, end_date, '[]') && daterange('2026-07-20', '2030-07-19', '[]'));

INSERT INTO legislature (term_id, label, start_date, end_date)
SELECT t.id, v.label, v.start_date, v.end_date
FROM term t
JOIN (VALUES
  ('2026 - 2027', DATE '2026-07-20', DATE '2027-07-19'),
  ('2027 - 2028', DATE '2027-07-20', DATE '2028-07-19'),
  ('2028 - 2029', DATE '2028-07-20', DATE '2029-07-19'),
  ('2029 - 2030', DATE '2029-07-20', DATE '2030-07-19')
) AS v (label, start_date, end_date)
  ON t.start_date <= v.start_date AND v.end_date <= t.end_date
WHERE NOT EXISTS (
  SELECT 1 FROM legislature l
  WHERE daterange(l.start_date, l.end_date, '[]') && daterange(v.start_date, v.end_date, '[]'));

DO $$
BEGIN
  IF (SELECT count(*) FROM legislature
      WHERE start_date >= '2026-07-20' AND end_date <= '2030-07-19') <> 4 THEN
    RAISE EXCEPTION 'term seed: expected 4 legislatures in 2026-07-20..2030-07-19';
  END IF;
END
$$;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

SELECT 1;

-- +goose StatementEnd
