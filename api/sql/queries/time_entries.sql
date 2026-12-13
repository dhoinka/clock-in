-- name: ListTimeEntriesForWorkday :many
SELECT * FROM time_entry WHERE workday_id = $1 ORDER BY start_ts NULLS LAST, id;

-- name: ListTimeEntriesForWorkdays :many
SELECT * FROM time_entry
WHERE workday_id = ANY(sqlc.arg(workday_ids)::bigint[])
ORDER BY workday_id, start_ts NULLS LAST, id;

-- name: ListTimeEntriesByType :many
SELECT sqlc.embed(time_entry), workday.date
FROM time_entry JOIN workday ON workday.id = time_entry.workday_id
WHERE time_entry.type = $1
ORDER BY time_entry.id;

-- name: CreateTimeEntry :one
INSERT INTO time_entry (workday_id, start_ts, end_ts, duration, type)
VALUES ($1, $2, $3, $4, $5) RETURNING *;

-- name: UpdateTimeEntryEnd :one
UPDATE time_entry SET end_ts = $2 WHERE id = $1 RETURNING *;

-- name: DeleteTimeEntry :execrows
DELETE FROM time_entry WHERE id = $1;

-- name: DeleteTimeEntriesForWorkday :exec
DELETE FROM time_entry WHERE workday_id = $1;

-- name: OldestMissingCheckout :one
SELECT w.date, min(e.start_ts)::timestamp AS started, count(*) OVER () AS date_count
FROM workday w JOIN time_entry e ON e.workday_id = w.id
WHERE w.date < $1 AND e.type = 'STANDARD' AND e.start_ts IS NOT NULL AND e.end_ts IS NULL
GROUP BY w.date
ORDER BY w.date
LIMIT 1;
