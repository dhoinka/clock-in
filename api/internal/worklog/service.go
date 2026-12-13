package worklog

import (
	"context"
	"errors"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/jackc/pgx/v5/pgtype"
)

type Service struct {
	store *db.Store
	now   func() time.Time
}

func NewService(store *db.Store, now func() time.Time) *Service {
	return &Service{store: store, now: now}
}

var ErrEntryNotFound = errors.New("Entry not found")

type invalidCorrection string

func (e invalidCorrection) Error() string { return string(e) }

type Day struct {
	Record    db.Workday
	Entries   []db.TimeEntry
	IsWorkday bool
}

type Status struct {
	Dashboard Dashboard
	CheckedIn bool
	Gross     time.Duration
	Balance   time.Duration
}

func (s *Service) localNow() time.Time {
	local := s.now()
	// The database and API store local clock readings as timestamps without a time zone.
	return time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), local.Minute(), local.Second(), local.Nanosecond(), time.UTC)
}

func dateOf(value time.Time) time.Time {
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
}

func asDate(date time.Time) pgtype.Date {
	return pgtype.Date{Time: date, Valid: true}
}

func (s *Service) Days(ctx context.Context, month time.Time) ([]Day, error) {
	now := s.localNow()
	if month.IsZero() {
		month = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	var days []Day
	err := s.store.WithTx(ctx, func(q *db.Queries) error {
		var err error
		days, err = monthWorkdays(ctx, q, month, now)
		return err
	})
	return days, err
}

func (s *Service) DeleteWorkdays(ctx context.Context) error {
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		if err := q.InvalidateSnapshot(ctx); err != nil {
			return err
		}
		return q.DeleteAllWorkdays(ctx)
	})
}

func (s *Service) ReplaceEntries(ctx context.Context, date time.Time, entries []db.CreateTimeEntryParams) (Day, error) {
	corrections := 0
	for _, entry := range entries {
		if entry.Type == correction {
			corrections++
		}
	}
	if corrections > 1 {
		return Day{}, invalidCorrection("Only one correction entry is allowed per day")
	}
	var result Day
	err := s.store.WithTx(ctx, func(q *db.Queries) error {
		var err error
		result, err = replaceDayEntries(ctx, q, date, entries, s.localNow())
		return err
	})
	return result, err
}

func (s *Service) DeleteEntry(ctx context.Context, id int64) error {
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		if err := q.InvalidateSnapshot(ctx); err != nil {
			return err
		}
		count, err := q.DeleteTimeEntry(ctx, id)
		if err != nil {
			return err
		}
		if count == 0 {
			return ErrEntryNotFound
		}
		return recalculate(ctx, q, s.localNow())
	})
}
