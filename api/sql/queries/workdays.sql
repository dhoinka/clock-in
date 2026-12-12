-- name: GetWorkday :one
SELECT * FROM workday WHERE date = $1;

-- name: ListWorkdays :many
SELECT * FROM workday ORDER BY date;

-- name: ListWorkdaysFrom :many
SELECT * FROM workday WHERE date >= $1 ORDER BY date;

-- name: ListWorkdaysInRange :many
SELECT * FROM workday
WHERE date BETWEEN sqlc.arg(start_date) AND sqlc.arg(end_date)
ORDER BY date;

-- name: CreateWorkday :one
INSERT INTO workday (date) VALUES ($1)
ON CONFLICT (date) DO UPDATE SET date = EXCLUDED.date
RETURNING *;

-- name: UpdateWorkdayTotals :one
UPDATE workday SET gross = $2, balance = $3 WHERE id = $1 RETURNING *;

-- name: DeleteAllWorkdays :exec
DELETE FROM workday;

-- name: FirstWorkdayDate :one
SELECT date FROM workday ORDER BY date LIMIT 1;
