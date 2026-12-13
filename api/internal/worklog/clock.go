package worklog

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (s *Service) CurrentStatus(ctx context.Context) (Status, error) {
	var result Status
	err := s.store.WithTx(ctx, func(q *db.Queries) error {
		var err error
		result, err = currentStatus(ctx, q, s.localNow())
		return err
	})
	return result, err
}

func (s *Service) ToggleEntry(ctx context.Context) (Status, error) {
	var result Status
	err := s.store.WithTx(ctx, func(q *db.Queries) error {
		var err error
		result, err = toggleEntry(ctx, q, s.localNow())
		return err
	})
	return result, err
}

func currentStatus(ctx context.Context, q *db.Queries, now time.Time) (Status, error) {
	date := asDate(dateOf(now))
	day, err := q.GetWorkday(ctx, date)
	if errors.Is(err, pgx.ErrNoRows) {
		return emptyStatus(ctx, q, now)
	}
	if err != nil {
		return Status{}, err
	}
	entries, err := q.ListTimeEntriesForWorkday(ctx, day.ID)
	if err != nil {
		return Status{}, err
	}

	return recalculateStatus(ctx, q, date, entries, now)
}

func toggleEntry(ctx context.Context, q *db.Queries, now time.Time) (Status, error) {
	date := asDate(dateOf(now))
	if err := q.InvalidateSnapshotFrom(ctx, date); err != nil {
		return Status{}, err
	}
	day, err := q.CreateWorkday(ctx, date)
	if err != nil {
		return Status{}, err
	}
	entries, err := q.ListTimeEntriesForWorkday(ctx, day.ID)
	if err != nil {
		return Status{}, err
	}
	timestamp := pgtype.Timestamp{Time: now, Valid: true}
	if index := lastOpenIndex(entries); index >= 0 {
		entry, err := q.UpdateTimeEntryEnd(ctx, db.UpdateTimeEntryEndParams{ID: entries[index].ID, EndTs: timestamp})
		if err != nil {
			return Status{}, err
		}
		entries[index] = entry
	} else {
		entry, err := q.CreateTimeEntry(ctx, db.CreateTimeEntryParams{WorkdayID: day.ID, StartTs: timestamp, Type: standard})
		if err != nil {
			return Status{}, err
		}
		entries = append(entries, entry)
	}
	return recalculateStatus(ctx, q, date, entries, now)
}

func lastOpenIndex(entries []db.TimeEntry) int {
	for i := len(entries) - 1; i >= 0; i-- {
		if isOpen(entries[i]) {
			return i
		}
	}
	return -1
}

func recalculateStatus(ctx context.Context, q *db.Queries, date pgtype.Date, entries []db.TimeEntry, now time.Time) (Status, error) {
	if err := recalculate(ctx, q, now); err != nil {
		return Status{}, err
	}
	day, err := q.GetWorkday(ctx, date)
	if err != nil {
		return Status{}, err
	}
	dashboard, err := buildDashboard(ctx, q, entries, now, time.Duration(day.Balance.Int64))
	if err != nil {
		return Status{}, err
	}
	return Status{
		Dashboard: dashboard,
		CheckedIn: slices.ContainsFunc(entries, isOpen),
		Gross:     time.Duration(day.Gross.Int64),
		Balance:   time.Duration(day.Balance.Int64),
	}, nil
}
