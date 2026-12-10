package db

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// WorklogQueries is the persistence boundary used by the worklog routes.
type WorklogQueries interface {
	AdvanceSnapshot(ctx context.Context, workdayID int64) error
	CreateEvent(ctx context.Context, arg CreateEventParams) (Event, error)
	CreateTimeEntry(ctx context.Context, arg CreateTimeEntryParams) (TimeEntry, error)
	CreateWorkday(ctx context.Context, date pgtype.Date) (Workday, error)
	DeleteAllWorkdays(ctx context.Context) error
	DeleteEvent(ctx context.Context, id int64) (int64, error)
	DeleteTimeEntriesForWorkday(ctx context.Context, workdayID int64) error
	DeleteTimeEntry(ctx context.Context, id int64) (int64, error)
	EnsureSetting(ctx context.Context) error
	GetEvent(ctx context.Context, id int64) (Event, error)
	GetSnapshotWorkday(ctx context.Context) (Workday, error)
	GetStoredSetting(ctx context.Context) (Setting, error)
	GetWorkday(ctx context.Context, date pgtype.Date) (Workday, error)
	InvalidateSnapshot(ctx context.Context) error
	InvalidateSnapshotFrom(ctx context.Context, date pgtype.Date) error
	ListEvents(ctx context.Context) ([]Event, error)
	ListEventsOverlapping(ctx context.Context, arg ListEventsOverlappingParams) ([]Event, error)
	ListTimeEntriesByType(ctx context.Context, entryType string) ([]ListTimeEntriesByTypeRow, error)
	ListTimeEntriesForWorkday(ctx context.Context, workdayID int64) ([]TimeEntry, error)
	ListTimeEntriesForWorkdays(ctx context.Context, workdayIDs []int64) ([]TimeEntry, error)
	ListWorkdays(ctx context.Context) ([]Workday, error)
	ListWorkdaysFrom(ctx context.Context, date pgtype.Date) ([]Workday, error)
	ListWorkdaysInRange(ctx context.Context, arg ListWorkdaysInRangeParams) ([]Workday, error)
	UpdateEvent(ctx context.Context, arg UpdateEventParams) (Event, error)
	UpdateSetting(ctx context.Context, arg UpdateSettingParams) (Setting, error)
	UpdateTimeEntryEnd(ctx context.Context, arg UpdateTimeEntryEndParams) (TimeEntry, error)
	UpdateWorkdayTotals(ctx context.Context, arg UpdateWorkdayTotalsParams) (Workday, error)
}

// Store provides direct queries and serialized worklog transactions.
type Store interface {
	WorklogQueries
	WithWorklogTx(context.Context, func(WorklogQueries) error) error
}

type postgresStore struct {
	*Queries
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) Store {
	return &postgresStore{Queries: New(pool), pool: pool}
}
