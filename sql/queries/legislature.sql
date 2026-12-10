-- name: CreateLegislature :one
INSERT INTO legislature (term_id, label, start_date, end_date)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetLegislatureByDate :one
SELECT *
FROM legislature
WHERE sqlc.arg(day)::date BETWEEN start_date AND end_date;
