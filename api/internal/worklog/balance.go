package worklog

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/dhoinka/clock-in/api-go/internal/duration"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func recalculate(ctx context.Context, q *db.Queries, now time.Time) error {
	today := dateOf(now)
	checkpoint, err := q.GetSnapshotWorkday(ctx)
	hasCheckpoint := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if hasCheckpoint && checkpoint.Date.Time.After(today) {
		if err := q.InvalidateSnapshot(ctx); err != nil {
			return err
		}
		hasCheckpoint = false
	}
	var days []db.Workday
	if hasCheckpoint {
		days, err = q.ListWorkdaysFrom(ctx, checkpoint.Date)
	} else {
		days, err = q.ListWorkdays(ctx)
	}
	if err != nil {
		return err
	}
	entries, err := entriesByWorkday(ctx, q, days)
	if err != nil {
		return err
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
		return err
	}

	var previousBalance *time.Duration
	checkpointEntries := entries[checkpoint.ID]
	if hasCheckpoint && checkpoint.Date.Time.Before(today) && schedule.isWorkday(checkpoint.Date.Time) &&
		(len(checkpointEntries) == 0 || lastOpenIndex(checkpointEntries) >= 0) {
		// A workday with no completed shift was provisional while it was current.
		// Reopen that calculation so it can include the now-due hours.
		if err := q.InvalidateSnapshot(ctx); err != nil {
			return err
		}
		previousDate := checkpoint.Date.Time.AddDate(0, 0, -1)
		previousDay, err := q.GetWorkday(ctx, asDate(previousDate))
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if !previousDay.Balance.Valid {
			return recalculate(ctx, q, now)
		}
		balance := time.Duration(previousDay.Balance.Int64)
		previousBalance = &balance
		hasCheckpoint = false
	}

	var latestActualDay db.Workday
	for date := first; len(days) > 0 || !date.After(today); {
		var day db.Workday
		if len(days) > 0 && (date.Equal(days[0].Date.Time) || date.After(today)) {
			// Include saved future dates without filling the gaps between them.
			day, days = days[0], days[1:]
		} else {
			day, err = q.CreateWorkday(ctx, asDate(date))
			if err != nil {
				return err
			}
		}
		date = day.Date.Time
		gross, balance, err := calculateDay(date, now, entries[day.ID], previousBalance, schedule)
		if err != nil {
			return err
		}
		if hasCheckpoint && day.ID == checkpoint.ID {
			balance = time.Duration(checkpoint.Balance.Int64)
		}
		totals := db.UpdateWorkdayTotalsParams{
			ID:      day.ID,
			Gross:   pgtype.Int8{Int64: int64(gross), Valid: true},
			Balance: pgtype.Int8{Int64: int64(balance), Valid: true},
		}
		if totals.Gross != day.Gross || totals.Balance != day.Balance {
			if _, err := q.UpdateWorkdayTotals(ctx, totals); err != nil {
				return err
			}
		}
		previousBalance = &balance
		if !date.After(today) {
			latestActualDay = day
		}
		date = date.AddDate(0, 0, 1)
	}
	if latestActualDay.Date.Valid {
		return q.AdvanceSnapshot(ctx, latestActualDay.ID)
	}
	return nil
}

func calculateDay(date, now time.Time, entries []db.TimeEntry, previous *time.Duration, s schedule) (time.Duration, time.Duration, error) {
	gross := calculateGross(entries, now, s.breakTime)
	isWorkday := s.isWorkday(date)
	var balance time.Duration
	if previous != nil {
		balance = *previous
	}
	switch {
	case len(entries) > 0 && !slices.ContainsFunc(entries, isOpen):
		balance += gross
		if isWorkday && (previous == nil || gross >= 0) {
			balance -= s.workingHours
		}
	case isWorkday && !date.Equal(dateOf(now)):
		balance -= s.workingHours
	}
	for _, entry := range entries {
		if entry.Type != correction {
			continue
		}
		if !entry.Duration.Valid {
			return 0, 0, invalidCorrection("Correction entries require a duration")
		}
		adjustment, ok := duration.Parse(entry.Duration.String)
		if !ok {
			return 0, 0, invalidCorrection("Invalid correction duration: " + entry.Duration.String)
		}
		balance += adjustment
	}
	return gross, balance, nil
}

func calculateGross(entries []db.TimeEntry, now time.Time, breakTime time.Duration) time.Duration {
	return measureWork(entries, now, breakTime).gross
}

type workTotals struct{ gross, deducted time.Duration }

func measureWork(entries []db.TimeEntry, now time.Time, breakTime time.Duration) workTotals {
	var totals workTotals
	firstStandard := true
	startOfDay := dateOf(now)
	for _, entry := range entries {
		if entry.Type != standard {
			continue
		}
		var worked time.Duration
		switch {
		case entry.StartTs.Valid && entry.EndTs.Valid:
			worked = entry.EndTs.Time.Sub(entry.StartTs.Time)
		case entry.StartTs.Valid && entry.StartTs.Time.After(startOfDay):
			worked = now.Sub(entry.StartTs.Time)
		}
		totals.gross += worked
		if firstStandard && worked > 6*time.Hour {
			totals.deducted = breakTime
			totals.gross -= breakTime
		}
		firstStandard = false
	}
	return totals
}
