package worklog

import (
	"context"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
)

func monthWorkdays(ctx context.Context, q *db.Queries, month, now time.Time) ([]Day, error) {
	if err := recalculate(ctx, q, now); err != nil {
		return nil, err
	}
	last := month.AddDate(0, 1, -1)
	days, err := q.ListWorkdaysInRange(ctx, db.ListWorkdaysInRangeParams{StartDate: asDate(month), EndDate: asDate(last)})
	if err != nil {
		return nil, err
	}
	entries, err := entriesByWorkday(ctx, q, days)
	if err != nil {
		return nil, err
	}
	schedule, err := loadSchedule(ctx, q, month, last)
	if err != nil {
		return nil, err
	}
	result := make([]Day, 0, last.Day())
	for date := month; !date.After(last); date = date.AddDate(0, 0, 1) {
		day := db.Workday{Date: asDate(date)}
		var dayEntries []db.TimeEntry
		if len(days) > 0 && days[0].Date.Time.Equal(date) {
			day, days = days[0], days[1:]
			dayEntries = entries[day.ID]
		}
		result = append(result, Day{Record: day, Entries: dayEntries, IsWorkday: schedule.isWorkday(date)})
	}
	return result, nil
}
