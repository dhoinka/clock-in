package worklog

import (
	"context"
	"errors"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func recalculate(ctx context.Context, q *db.Queries, now time.Time) error {
	days, opening, err := balanceWindow(ctx, q, dateOf(now))
	if err != nil {
		return err
	}
	latest, err := recalculateDays(ctx, q, now, days, opening)
	if err != nil {
		return err
	}
	if latest.Date.Valid {
		return q.AdvanceSnapshot(ctx, latest.ID)
	}
	return nil
}

// Replay the checkpoint itself: its gross can still change while a shift
// is open, and a provisional day can become chargeable at midnight.
func balanceWindow(ctx context.Context, q *db.Queries, today time.Time) ([]db.Workday, *time.Duration, error) {
	checkpoint, err := q.GetSnapshotWorkday(ctx)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, err
	}
	hasCheckpoint := err == nil
	if hasCheckpoint && !checkpoint.Date.Time.Equal(today) {
		// A past checkpoint may still have provisional totals. A future
		// checkpoint cannot seed today's balance.
		if err := q.InvalidateSnapshot(ctx); err != nil {
			return nil, nil, err
		}
	}
	if hasCheckpoint && !checkpoint.Date.Time.After(today) {
		previous := checkpoint.Date.Time.AddDate(0, 0, -1)
		days, err := q.ListWorkdaysFrom(ctx, asDate(previous))
		if err != nil {
			return nil, nil, err
		}
		if len(days) > 0 && days[0].Date.Time.Equal(previous) && days[0].Balance.Valid {
			opening := time.Duration(days[0].Balance.Int64)
			return days[1:], &opening, nil
		}
	}
	// No usable predecessor. Start at the beginning of recorded history.
	days, err := q.ListWorkdays(ctx)
	return days, nil, err
}

func recalculateDays(ctx context.Context, q *db.Queries, now time.Time, days []db.Workday, opening *time.Duration) (db.Workday, error) {
	today := dateOf(now)
	entries, err := entriesByWorkday(ctx, q, days)
	if err != nil {
		return db.Workday{}, err
	}

	first, last := today, today
	if len(days) > 0 {
		first = days[0].Date.Time
		if savedLast := days[len(days)-1].Date.Time; savedLast.After(last) {
			last = savedLast
		}
	}
	schedule, err := loadSchedule(ctx, q, first, last)
	if err != nil {
		return db.Workday{}, err
	}

	var balance time.Duration
	if opening != nil {
		balance = *opening
	}
	firstDay := opening == nil
	var latestActualDay db.Workday
	for date := first; len(days) > 0 || !date.After(today); {
		var day db.Workday
		if len(days) > 0 && (date.Equal(days[0].Date.Time) || date.After(today)) {
			// Include saved future dates without filling the gaps between them.
			day, days = days[0], days[1:]
		} else {
			day, err = q.CreateWorkday(ctx, asDate(date))
			if err != nil {
				return db.Workday{}, err
			}
		}
		date = day.Date.Time
		gross, delta, err := calculateDay(date, now, entries[day.ID], firstDay, schedule)
		if err != nil {
			return db.Workday{}, err
		}
		balance += delta
		totals := db.UpdateWorkdayTotalsParams{
			ID:      day.ID,
			Gross:   pgtype.Int8{Int64: int64(gross), Valid: true},
			Balance: pgtype.Int8{Int64: int64(balance), Valid: true},
		}
		if totals.Gross != day.Gross || totals.Balance != day.Balance {
			if _, err := q.UpdateWorkdayTotals(ctx, totals); err != nil {
				return db.Workday{}, err
			}
		}
		firstDay = false
		if !date.After(today) {
			latestActualDay = day
		}
		date = date.AddDate(0, 0, 1)
	}
	return latestActualDay, nil
}
