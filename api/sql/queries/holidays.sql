-- name: HolidayYearLoaded :one
SELECT EXISTS (SELECT 1 FROM holiday_sync WHERE sync_year = $1);

-- name: ImportHolidays :exec
WITH removed AS (
    DELETE FROM event
    WHERE type = 'HOLIDAY'
      AND start_date >= make_date(@sync_year::int, 1, 1)
      AND start_date < make_date((@sync_year::int) + 1, 1, 1)
), imported AS (
    INSERT INTO event (title, start_date, end_date, all_day, type, status)
    SELECT name, day, day, true, 'HOLIDAY', 'APPROVED'
    FROM (SELECT unnest(@names::text[]) AS name, unnest(@dates::date[]) AS day) AS holidays
), invalidated AS (
    UPDATE snapshot SET workday_id = NULL
    FROM workday
    WHERE snapshot.id = 1 AND snapshot.workday_id = workday.id
      AND workday.date >= make_date(@sync_year::int, 1, 1)
)
INSERT INTO holiday_sync (sync_year, fetched_at) VALUES (@sync_year, LOCALTIMESTAMP);
