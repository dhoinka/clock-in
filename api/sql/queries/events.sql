-- name: ListEvents :many
SELECT * FROM event ORDER BY start_date, id;

-- name: ListEventsOverlapping :many
SELECT * FROM event
WHERE start_date <= sqlc.arg(end_date) AND end_date >= sqlc.arg(start_date)
ORDER BY start_date, id;

-- name: GetEvent :one
SELECT * FROM event WHERE id = $1;

-- name: CreateEvent :one
INSERT INTO event (title, all_day, type, status, start_date, end_date)
VALUES ($1, $2, $3, $4, $5, $6) RETURNING *;

-- name: UpdateEvent :one
UPDATE event SET title = $2, all_day = $3, type = $4, start_date = $5, end_date = $6
WHERE id = $1 RETURNING *;

-- name: DeleteEvent :execrows
DELETE FROM event WHERE id = $1;
