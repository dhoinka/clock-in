package worklog

import (
	"context"
	"net/http"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/labstack/echo/v5"
)

type routes struct {
	queries  db.WorklogQueries
	transact func(context.Context, func(db.WorklogQueries) error) error
	location *time.Location
	now      func() time.Time
}

func Register(e *echo.Echo, queries db.WorklogQueries, transact func(context.Context, func(db.WorklogQueries) error) error, location *time.Location) {
	registerRoutes(e, routes{queries: queries, transact: transact, location: location, now: time.Now})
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

func (h routes) respond(c *echo.Context, run func(context.Context, db.WorklogQueries, time.Time) (any, error)) error {
	ctx := c.Request().Context()
	var body any
	err := h.transact(ctx, func(q db.WorklogQueries) error {
		var err error
		local := h.now().In(h.location)
		// The database and API store local clock readings as timestamps without a time zone.
		now := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), local.Minute(), local.Second(), local.Nanosecond(), time.UTC)
		body, err = run(ctx, q, now)
		return err
	})
	if err != nil {
		return err
	}
	if body == nil {
		return c.NoContent(http.StatusOK)
	}
	return c.JSON(http.StatusOK, body)
}

func dateOf(value time.Time) time.Time {
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
}

func asDate(date time.Time) pgtype.Date {
	return pgtype.Date{Time: date, Valid: true}
}
