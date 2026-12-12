package worklog

import (
	"context"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
)

const (
	standard   = "STANDARD"
	correction = "CORRECTION"
)

func (s *Service) Entries(ctx context.Context, kind string) ([]db.ListTimeEntriesByTypeRow, error) {
	entryType := standard
	if kind == "correction" {
		entryType = correction
	}
	return s.store.ListTimeEntriesByType(ctx, entryType)
}

func replaceDayEntries(ctx context.Context, q *db.Queries, date time.Time, entries []db.CreateTimeEntryParams, now time.Time) (Day, error) {
	if err := q.InvalidateSnapshotFrom(ctx, asDate(date)); err != nil {
		return Day{}, err
	}
	day, err := q.CreateWorkday(ctx, asDate(date))
	if err != nil {
		return Day{}, err
	}
	if err := q.DeleteTimeEntriesForWorkday(ctx, day.ID); err != nil {
		return Day{}, err
	}
	for _, entry := range entries {
		entry.WorkdayID = day.ID
		if _, err := q.CreateTimeEntry(ctx, entry); err != nil {
			return Day{}, err
		}
	}
	if err := recalculate(ctx, q, now); err != nil {
		return Day{}, err
	}
	day, err = q.GetWorkday(ctx, asDate(date))
	if err != nil {
		return Day{}, err
	}
	saved, err := q.ListTimeEntriesForWorkday(ctx, day.ID)
	if err != nil {
		return Day{}, err
	}
	schedule, err := loadSchedule(ctx, q, date, date)
	if err != nil {
		return Day{}, err
	}
	return Day{Record: day, Entries: saved, IsWorkday: schedule.isWorkday(date)}, nil
}

func entriesByWorkday(ctx context.Context, q *db.Queries, days []db.Workday) (map[int64][]db.TimeEntry, error) {
	entriesByID := make(map[int64][]db.TimeEntry)
	if len(days) == 0 {
		return entriesByID, nil
	}
	ids := make([]int64, 0, len(days))
	for _, day := range days {
		ids = append(ids, day.ID)
	}
	entries, err := q.ListTimeEntriesForWorkdays(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		entriesByID[entry.WorkdayID] = append(entriesByID[entry.WorkdayID], entry)
	}
	return entriesByID, nil
}

func isOpen(entry db.TimeEntry) bool {
	return entry.Type == standard && entry.StartTs.Valid && !entry.EndTs.Valid
}
