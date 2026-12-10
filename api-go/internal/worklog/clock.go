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
	"github.com/labstack/echo/v5"
)

type statusResponse struct {
	CheckedIn bool   `json:"checkedIn"`
	Gross     string `json:"gross"`
	Balance   string `json:"balance"`
}

func (h routes) getStatus(c *echo.Context) error {
	return h.respond(c, func(ctx context.Context, q db.WorklogQueries, now time.Time) (any, error) {
		return currentStatus(ctx, q, now)
	})
}

func (h routes) recordEntry(c *echo.Context) error {
	return h.respond(c, func(ctx context.Context, q db.WorklogQueries, now time.Time) (any, error) {
		return toggleEntry(ctx, q, now)
	})
}

func currentStatus(ctx context.Context, q db.WorklogQueries, now time.Time) (statusResponse, error) {
	date := asDate(dateOf(now))
	day, err := q.GetWorkday(ctx, date)
	if errors.Is(err, pgx.ErrNoRows) {
		return statusResponse{Gross: "0m", Balance: "0m"}, nil
	}
	if err != nil {
		return statusResponse{}, err
	}
	entries, err := q.ListTimeEntriesForWorkday(ctx, day.ID)
	if err != nil {
		return statusResponse{}, err
	}
	if len(entries) == 0 {
		return statusResponse{Gross: "0m", Balance: "0m"}, nil
	}
	return recalculateStatus(ctx, q, date, entries, now)
}

func toggleEntry(ctx context.Context, q db.WorklogQueries, now time.Time) (statusResponse, error) {
	date := asDate(dateOf(now))
	if err := q.InvalidateSnapshotFrom(ctx, date); err != nil {
		return statusResponse{}, err
	}
	day, err := q.CreateWorkday(ctx, date)
	if err != nil {
		return statusResponse{}, err
	}
	entries, err := q.ListTimeEntriesForWorkday(ctx, day.ID)
	if err != nil {
		return statusResponse{}, err
	}
	timestamp := pgtype.Timestamp{Time: now, Valid: true}
	if index := lastOpenIndex(entries); index >= 0 {
		entry, err := q.UpdateTimeEntryEnd(ctx, db.UpdateTimeEntryEndParams{ID: entries[index].ID, EndTs: timestamp})
		if err != nil {
			return statusResponse{}, err
		}
		entries[index] = entry
	} else {
		entry, err := q.CreateTimeEntry(ctx, db.CreateTimeEntryParams{WorkdayID: day.ID, StartTs: timestamp, Type: standard})
		if err != nil {
			return statusResponse{}, err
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

func recalculateStatus(ctx context.Context, q db.WorklogQueries, date pgtype.Date, entries []db.TimeEntry, now time.Time) (statusResponse, error) {
	if err := recalculate(ctx, q, now); err != nil {
		return statusResponse{}, err
	}
	day, err := q.GetWorkday(ctx, date)
	if err != nil {
		return statusResponse{}, err
	}
	return statusResponse{
		CheckedIn: slices.ContainsFunc(entries, isOpen),
		Gross:     duration.Format(time.Duration(day.Gross.Int64)),
		Balance:   duration.Format(time.Duration(day.Balance.Int64)),
	}, nil
}
