-- name: HolidayYearLoaded :one
SELECT EXISTS (SELECT 1 FROM holiday_sync WHERE sync_year = $1);

-- name: ClaimHolidayYear :execrows
INSERT INTO holiday_sync (sync_year, fetched_at) VALUES ($1, LOCALTIMESTAMP)
ON CONFLICT (sync_year) DO NOTHING;

-- name: DeleteYearHolidays :exec
DELETE FROM event WHERE type = 'HOLIDAY'
AND start_date >= sqlc.arg(year_start)::date
AND start_date < sqlc.arg(year_start)::date + INTERVAL '1 year';
