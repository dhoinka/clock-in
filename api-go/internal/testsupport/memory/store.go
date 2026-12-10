// Package memory provides an isolated worklog store for unit tests.
// Arrange fixtures and inspect state outside concurrent requests.
package memory

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type Store struct {
	*records
	mu sync.Mutex
}

type records struct {
	nextID     int64
	days       map[int64]db.Workday
	entries    map[int64]db.TimeEntry
	events     map[int64]db.Event
	setting    db.Setting
	checkpoint int64
}

func New() *Store {
	return &Store{records: &records{
		days:    make(map[int64]db.Workday),
		entries: make(map[int64]db.TimeEntry),
		events:  make(map[int64]db.Event),
	}}
}

// WithWorklogTx commits the test data only after the callback succeeds.
func (s *Store) WithWorklogTx(_ context.Context, run func(db.WorklogQueries) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	pending := *s.records
	pending.days = maps.Clone(pending.days)
	pending.entries = maps.Clone(pending.entries)
	pending.events = maps.Clone(pending.events)
	if err := run(&pending); err != nil {
		return err
	}
	*s.records = pending
	return nil
}

func (r *records) newID() int64 {
	r.nextID++
	return r.nextID
}

func (r *records) GetStoredSetting(context.Context) (db.Setting, error) {
	if r.setting.ID == 0 {
		return db.Setting{}, pgx.ErrNoRows
	}
	return r.setting, nil
}

func (r *records) EnsureSetting(context.Context) error {
	if r.setting.ID == 0 {
		r.setting = db.Setting{ID: 1, WorkingHours: int64(8 * time.Hour), BreakTime: int64(30 * time.Minute), WorkingDays: 31}
	}
	return nil
}

func (r *records) UpdateSetting(_ context.Context, p db.UpdateSettingParams) (db.Setting, error) {
	r.setting = db.Setting{ID: 1, WorkingHours: p.WorkingHours, BreakTime: p.BreakTime, WorkingDays: p.WorkingDays}
	return r.setting, nil
}

func (r *records) GetSnapshotWorkday(context.Context) (db.Workday, error) {
	return lookup(r.days, r.checkpoint)
}

func (r *records) InvalidateSnapshot(context.Context) error {
	r.checkpoint = 0
	return nil
}

func (r *records) InvalidateSnapshotFrom(_ context.Context, date pgtype.Date) error {
	if day, ok := r.days[r.checkpoint]; ok && !day.Date.Time.Before(date.Time) {
		r.checkpoint = 0
	}
	return nil
}

func (r *records) AdvanceSnapshot(_ context.Context, id int64) error {
	if target, ok := r.days[id]; ok && (r.checkpoint == 0 || target.Date.Time.After(r.days[r.checkpoint].Date.Time)) {
		r.checkpoint = id
	}
	return nil
}

func (r *records) GetWorkday(_ context.Context, date pgtype.Date) (db.Workday, error) {
	for _, day := range r.days {
		if day.Date.Time.Equal(date.Time) {
			return day, nil
		}
	}
	return db.Workday{}, pgx.ErrNoRows
}

func (r *records) CreateWorkday(ctx context.Context, date pgtype.Date) (db.Workday, error) {
	if day, err := r.GetWorkday(ctx, date); err == nil {
		return day, nil
	}
	day := db.Workday{ID: r.newID(), Date: date}
	r.days[day.ID] = day
	return day, nil
}

func (r *records) UpdateWorkdayTotals(_ context.Context, p db.UpdateWorkdayTotalsParams) (db.Workday, error) {
	day, err := lookup(r.days, p.ID)
	if err != nil {
		return day, err
	}
	day.Gross = p.Gross
	day.Balance = p.Balance
	r.days[day.ID] = day
	return day, nil
}

func (r *records) DeleteAllWorkdays(context.Context) error {
	clear(r.days)
	clear(r.entries)
	r.checkpoint = 0
	return nil
}

func (r *records) ListWorkdays(context.Context) ([]db.Workday, error) {
	return r.listDays(func(db.Workday) bool { return true }), nil
}

func (r *records) ListWorkdaysFrom(_ context.Context, date pgtype.Date) ([]db.Workday, error) {
	return r.listDays(func(day db.Workday) bool { return !day.Date.Time.Before(date.Time) }), nil
}

func (r *records) ListWorkdaysInRange(_ context.Context, p db.ListWorkdaysInRangeParams) ([]db.Workday, error) {
	return r.listDays(func(day db.Workday) bool {
		return !day.Date.Time.Before(p.StartDate.Time) && !day.Date.Time.After(p.EndDate.Time)
	}), nil
}

func (r *records) listDays(include func(db.Workday) bool) []db.Workday {
	var days []db.Workday
	for _, day := range r.days {
		if include(day) {
			days = append(days, day)
		}
	}
	slices.SortFunc(days, func(a, b db.Workday) int { return a.Date.Time.Compare(b.Date.Time) })
	return days
}

func (r *records) CreateTimeEntry(_ context.Context, p db.CreateTimeEntryParams) (db.TimeEntry, error) {
	entry := db.TimeEntry{ID: r.newID(), WorkdayID: p.WorkdayID, Type: p.Type, StartTs: p.StartTs, EndTs: p.EndTs, Duration: p.Duration}
	r.entries[entry.ID] = entry
	return entry, nil
}

func (r *records) UpdateTimeEntryEnd(_ context.Context, p db.UpdateTimeEntryEndParams) (db.TimeEntry, error) {
	entry, err := lookup(r.entries, p.ID)
	if err != nil {
		return entry, err
	}
	entry.EndTs = p.EndTs
	r.entries[entry.ID] = entry
	return entry, nil
}

func (r *records) DeleteTimeEntry(_ context.Context, id int64) (int64, error) {
	return remove(r.entries, id), nil
}

func (r *records) DeleteTimeEntriesForWorkday(_ context.Context, id int64) error {
	maps.DeleteFunc(r.entries, func(_ int64, entry db.TimeEntry) bool { return entry.WorkdayID == id })
	return nil
}

func (r *records) ListTimeEntriesForWorkday(ctx context.Context, id int64) ([]db.TimeEntry, error) {
	return r.ListTimeEntriesForWorkdays(ctx, []int64{id})
}

func (r *records) ListTimeEntriesForWorkdays(_ context.Context, ids []int64) ([]db.TimeEntry, error) {
	var entries []db.TimeEntry
	for _, entry := range r.entries {
		if slices.Contains(ids, entry.WorkdayID) {
			entries = append(entries, entry)
		}
	}
	slices.SortFunc(entries, func(a, b db.TimeEntry) int {
		if order := cmp.Compare(a.WorkdayID, b.WorkdayID); order != 0 {
			return order
		}
		if a.StartTs.Valid != b.StartTs.Valid {
			if a.StartTs.Valid {
				return -1
			}
			return 1
		}
		if order := a.StartTs.Time.Compare(b.StartTs.Time); order != 0 {
			return order
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return entries, nil
}

func (r *records) ListTimeEntriesByType(_ context.Context, kind string) ([]db.ListTimeEntriesByTypeRow, error) {
	var rows []db.ListTimeEntriesByTypeRow
	for _, entry := range r.entries {
		if entry.Type == kind {
			rows = append(rows, db.ListTimeEntriesByTypeRow{TimeEntry: entry, Date: r.days[entry.WorkdayID].Date})
		}
	}
	slices.SortFunc(rows, func(a, b db.ListTimeEntriesByTypeRow) int { return cmp.Compare(a.TimeEntry.ID, b.TimeEntry.ID) })
	return rows, nil
}

func (r *records) CreateEvent(_ context.Context, p db.CreateEventParams) (db.Event, error) {
	event := db.Event{ID: r.newID(), Title: p.Title, Type: p.Type, Status: p.Status, StartDate: p.StartDate, EndDate: p.EndDate, AllDay: p.AllDay}
	r.events[event.ID] = event
	return event, nil
}

func (r *records) GetEvent(_ context.Context, id int64) (db.Event, error) {
	return lookup(r.events, id)
}

func (r *records) UpdateEvent(_ context.Context, p db.UpdateEventParams) (db.Event, error) {
	event, err := lookup(r.events, p.ID)
	if err != nil {
		return event, err
	}
	event.Title = p.Title
	event.Type = p.Type
	event.StartDate = p.StartDate
	event.EndDate = p.EndDate
	event.AllDay = p.AllDay
	r.events[event.ID] = event
	return event, nil
}

func (r *records) DeleteEvent(_ context.Context, id int64) (int64, error) {
	return remove(r.events, id), nil
}

func (r *records) ListEvents(context.Context) ([]db.Event, error) {
	return r.listEvents(func(db.Event) bool { return true }), nil
}

func (r *records) ListEventsOverlapping(_ context.Context, p db.ListEventsOverlappingParams) ([]db.Event, error) {
	return r.listEvents(func(event db.Event) bool {
		return event.StartDate.Valid && event.EndDate.Valid &&
			!event.StartDate.Time.After(p.EndDate.Time) && !event.EndDate.Time.Before(p.StartDate.Time)
	}), nil
}

func (r *records) listEvents(include func(db.Event) bool) []db.Event {
	var events []db.Event
	for _, event := range r.events {
		if include(event) {
			events = append(events, event)
		}
	}
	slices.SortFunc(events, func(a, b db.Event) int {
		if order := a.StartDate.Time.Compare(b.StartDate.Time); order != 0 {
			return order
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return events
}

func lookup[T any](items map[int64]T, id int64) (T, error) {
	value, exists := items[id]
	if !exists {
		return value, pgx.ErrNoRows
	}
	return value, nil
}

func remove[T any](items map[int64]T, id int64) int64 {
	if _, exists := items[id]; !exists {
		return 0
	}
	delete(items, id)
	return 1
}

// SetEventStatus arranges a historical event status not exposed by the routes.
func (s *Store) SetEventStatus(_ context.Context, id int64, status pgtype.Text) error {
	event, err := lookup(s.events, id)
	if err != nil {
		return err
	}
	event.Status = status
	s.events[id] = event
	return nil
}
