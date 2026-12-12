package worklog

import (
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/labstack/echo/v5"
)

type routes struct {
	queries  db.WorklogQueries
	location *time.Location
	now      func() time.Time
}

func Register(e *echo.Echo, queries db.WorklogQueries) {
	registerRoutes(e, routes{queries: queries, location: time.Local, now: time.Now})
}

func registerRoutes(e *echo.Echo, h routes) {
	e.GET("/status", h.getStatus)
	e.POST("/status", h.recordEntry)
	e.GET("/entries", h.listEntries)
	e.PUT("/entries", h.replaceEntries)
	e.DELETE("/entries/:id", h.deleteEntry)
	e.GET("/workdays", h.listWorkdays)
	e.GET("/workdays/:month", h.listWorkdays)
	e.DELETE("/workdays", h.deleteWorkdays)
}

func (h routes) localNow() time.Time {
	local := h.now().In(h.location)
	// The database and API store local clock readings as timestamps without a time zone.
	return time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), local.Minute(), local.Second(), local.Nanosecond(), time.UTC)
}

func dateOf(value time.Time) time.Time {
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
}

func asDate(date time.Time) pgtype.Date {
	return pgtype.Date{Time: date, Valid: true}
}
