-- name: GetStoredSetting :one
SELECT * FROM setting WHERE id = 1;

-- name: EnsureSetting :exec
INSERT INTO setting (id, working_hours, break_time, working_days)
VALUES (1, 28800000000000, 1800000000000, 31)
ON CONFLICT (id) DO NOTHING;

-- name: UpdateSetting :one
INSERT INTO setting (id, working_hours, break_time, working_days)
VALUES (1, $1, $2, $3)
ON CONFLICT (id) DO UPDATE SET
    working_hours = EXCLUDED.working_hours,
    break_time = EXCLUDED.break_time,
    working_days = EXCLUDED.working_days
RETURNING *;
