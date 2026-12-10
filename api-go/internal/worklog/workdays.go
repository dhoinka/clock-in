package worklog

import (
	"context"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/dhoinka/clock-in/api-go/internal/duration"
	"github.com/dhoinka/clock-in/api-go/internal/httpapi"
	"github.com/labstack/echo/v5"
)

type workdayResponse struct {
	Date    string          `json:"date"`
	Entries []entryResponse `json:"entries"`
	Gross   *string         `json:"gross,omitempty"`
	Balance *string         `json:"balance,omitempty"`
	Workday bool            `json:"workday"`
}

func (h routes) listWorkdays(c *echo.Context) error {
	value := c.Param("month")
	var month time.Time
	if value != "" {
		var err error
		month, err = time.Parse("2006-01", value)
		if err != nil {
			return httpapi.BadRequest("Invalid month; expected yyyy-MM")
		}
	}
	return h.respond(c, func(ctx context.Context, q db.WorklogQueries, now time.Time) (any, error) {
		if value == "" {
			month = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		}
		return monthWorkdays(ctx, q, month, now)
	})
}

func (h routes) deleteWorkdays(c *echo.Context) error {
	return h.respond(c, func(ctx context.Context, q db.WorklogQueries, _ time.Time) (any, error) {
		if err := q.InvalidateSnapshot(ctx); err != nil {
			return nil, err
		}
		return nil, q.DeleteAllWorkdays(ctx)
	})
}

func monthWorkdays(ctx context.Context, q db.WorklogQueries, month, now time.Time) ([]workdayResponse, error) {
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
	result := make([]workdayResponse, 0, last.Day())
	for date := month; !date.After(last); date = date.AddDate(0, 0, 1) {
		day := db.Workday{Date: asDate(date)}
		var dayEntries []db.TimeEntry
		if len(days) > 0 && days[0].Date.Time.Equal(date) {
			day, days = days[0], days[1:]
			dayEntries = entries[day.ID]
		}
		result = append(result, toWorkdayResponse(day, dayEntries, schedule.isWorkday(date)))
	}
	return result, nil
}

func toWorkdayResponse(day db.Workday, entries []db.TimeEntry, isWorkday bool) workdayResponse {
	result := workdayResponse{
		Date:    day.Date.Time.Format(time.DateOnly),
		Entries: make([]entryResponse, 0, len(entries)),
		Workday: isWorkday,
	}
	for _, entry := range entries {
		result.Entries = append(result.Entries, toEntryResponse(entry, day.Date.Time))
	}
	if day.Gross.Valid {
		gross := duration.Format(time.Duration(day.Gross.Int64))
		result.Gross = &gross
	}
	if day.Balance.Valid {
		balance := duration.Format(time.Duration(day.Balance.Int64))
		result.Balance = &balance
	}
	return result
}
