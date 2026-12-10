package worklog

import (
	"context"
	"slices"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/dhoinka/clock-in/api-go/internal/settings"
)

type schedule struct {
	workingHours time.Duration
	breakTime    time.Duration
	workingDays  int64
	events       []db.Event
}

func loadSchedule(ctx context.Context, q db.WorklogQueries, start, end time.Time) (schedule, error) {
	setting, err := settings.Current(ctx, q)
	if err != nil {
		return schedule{}, err
	}
	events, err := q.ListEventsOverlapping(ctx, db.ListEventsOverlappingParams{StartDate: asDate(start), EndDate: asDate(end)})
	if err != nil {
		return schedule{}, err
	}
	return schedule{
		workingHours: time.Duration(setting.WorkingHours),
		breakTime:    time.Duration(setting.BreakTime),
		workingDays:  setting.WorkingDays,
		events:       events,
	}, nil
}

func (s schedule) isWorkday(date time.Time) bool {
	weekday := (int(date.Weekday()) + 6) % 7 // Monday is bit 0.
	if s.workingDays&(1<<weekday) == 0 {
		return false
	}
	return !slices.ContainsFunc(s.events, func(event db.Event) bool {
		return !date.Before(event.StartDate.Time) && !date.After(event.EndDate.Time)
	})
}
