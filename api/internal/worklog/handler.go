package worklog

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/duration"
	"github.com/dhoinka/clock-in/api-go/internal/httpapi"
	"github.com/labstack/echo/v5"
)

type handler struct{ service *Service }

func Register(e *echo.Echo, service *Service) {
	h := handler{service: service}
	e.GET("/status", h.getStatus)
	e.POST("/status", h.recordEntry)
	e.GET("/entries", h.listEntries)
	e.PUT("/entries", h.replaceEntries)
	e.DELETE("/entries/:id", h.deleteEntry)
	e.GET("/workdays", h.listWorkdays)
	e.GET("/workdays/:month", h.listWorkdays)
	e.DELETE("/workdays", h.deleteWorkdays)
}

func worklogError(err error) error {
	var invalid invalidCorrection
	switch {
	case errors.Is(err, ErrEntryNotFound):
		return httpapi.NotFound(err.Error())
	case errors.As(err, &invalid):
		return httpapi.BadRequest(err.Error())
	default:
		return err
	}
}

type statusResponse struct {
	Dashboard Dashboard `json:"dashboard"`
	CheckedIn bool      `json:"checkedIn"`
	Gross     string    `json:"gross"`
	Balance   string    `json:"balance"`
}

func toStatusResponse(status Status) statusResponse {
	return statusResponse{
		Dashboard: status.Dashboard,
		CheckedIn: status.CheckedIn,
		Gross:     duration.Format(status.Gross),
		Balance:   duration.Format(status.Balance),
	}
}

func (h handler) getStatus(c *echo.Context) error {
	status, err := h.service.CurrentStatus(c.Request().Context())
	if err != nil {
		return worklogError(err)
	}
	return c.JSON(http.StatusOK, toStatusResponse(status))
}

func (h handler) recordEntry(c *echo.Context) error {
	status, err := h.service.ToggleEntry(c.Request().Context())
	if err != nil {
		return worklogError(err)
	}
	return c.JSON(http.StatusOK, toStatusResponse(status))
}

type entryResponse struct {
	ID       int64   `json:"id"`
	Type     string  `json:"type"`
	Date     string  `json:"date"`
	Start    *string `json:"start,omitempty"`
	End      *string `json:"end,omitempty"`
	Duration *string `json:"duration,omitempty"`
}

func (h handler) listEntries(c *echo.Context) error {
	entryType := c.QueryParam("type")
	rows, err := h.service.Entries(c.Request().Context(), entryType)
	if err != nil {
		return worklogError(err)
	}
	entries := make([]entryResponse, 0, len(rows))
	for _, row := range rows {
		entries = append(entries, toEntryResponse(row.TimeEntry, row.Date.Time))
	}
	return c.JSON(http.StatusOK, entries)
}

func (h handler) replaceEntries(c *echo.Context) error {
	input := replaceEntriesRequest{Entries: []*entryRequest{}}
	if err := httpapi.Decode(c, &input); err != nil {
		return err
	}
	date, entries, err := input.validate()
	if err != nil {
		return err
	}
	day, err := h.service.ReplaceEntries(c.Request().Context(), date, entries)
	if err != nil {
		return worklogError(err)
	}
	return c.JSON(http.StatusOK, toWorkdayResponse(day))
}

func (h handler) deleteEntry(c *echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return httpapi.BadRequest("Invalid entry id")
	}
	if err := h.service.DeleteEntry(c.Request().Context(), id); err != nil {
		return worklogError(err)
	}
	return c.NoContent(http.StatusOK)
}

type workdayResponse struct {
	Date    string          `json:"date"`
	Entries []entryResponse `json:"entries"`
	Gross   *string         `json:"gross,omitempty"`
	Balance *string         `json:"balance,omitempty"`
	Workday bool            `json:"workday"`
}

func (h handler) listWorkdays(c *echo.Context) error {
	value := c.Param("month")
	var month time.Time
	if value != "" {
		var err error
		month, err = time.Parse("2006-01", value)
		if err != nil {
			return httpapi.BadRequest("Invalid month; expected yyyy-MM")
		}
	}

	days, err := h.service.Days(c.Request().Context(), month)
	if err != nil {
		return worklogError(err)
	}
	result := make([]workdayResponse, 0, len(days))
	for _, day := range days {
		result = append(result, toWorkdayResponse(day))
	}
	return c.JSON(http.StatusOK, result)
}

func (h handler) deleteWorkdays(c *echo.Context) error {
	if err := h.service.DeleteWorkdays(c.Request().Context()); err != nil {
		return err
	}
	return c.NoContent(http.StatusOK)
}

func toWorkdayResponse(value Day) workdayResponse {
	day, entries, isWorkday := value.Record, value.Entries, value.IsWorkday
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
