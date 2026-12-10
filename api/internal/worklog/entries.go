package worklog

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/dhoinka/clock-in/api-go/internal/duration"
	"github.com/dhoinka/clock-in/api-go/internal/httpapi"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/labstack/echo/v5"
)

const (
	standard   = "STANDARD"
	correction = "CORRECTION"
)

type entryResponse struct {
	ID       int64   `json:"id"`
	Type     string  `json:"type"`
	Date     string  `json:"date"`
	Start    *string `json:"start,omitempty"`
	End      *string `json:"end,omitempty"`
	Duration *string `json:"duration,omitempty"`
}

func (h routes) listEntries(c *echo.Context) error {
	entryType := standard
	if c.QueryParam("type") == "correction" {
		entryType = correction
	}
	rows, err := h.queries.ListTimeEntriesByType(c.Request().Context(), entryType)
	if err != nil {
		return err
	}
	entries := make([]entryResponse, 0, len(rows))
	for _, row := range rows {
		entries = append(entries, toEntryResponse(row.TimeEntry, row.Date.Time))
	}
	return c.JSON(http.StatusOK, entries)
}

func (h routes) replaceEntries(c *echo.Context) error {
	input := replaceEntriesRequest{Entries: []*entryRequest{}}
	if err := httpapi.Decode(c, &input); err != nil {
		return err
	}
	date, entries, err := input.validate()
	if err != nil {
		return err
	}
	return h.respond(c, func(ctx context.Context, q db.WorklogQueries, now time.Time) (any, error) {
		return replaceDayEntries(ctx, q, date, entries, now)
	})
}

func (h routes) deleteEntry(c *echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return httpapi.BadRequest("Invalid entry id")
	}
	return h.respond(c, func(ctx context.Context, q db.WorklogQueries, now time.Time) (any, error) {
		return nil, removeEntry(ctx, q, id, now)
	})
}

func replaceDayEntries(ctx context.Context, q db.WorklogQueries, date time.Time, entries []db.CreateTimeEntryParams, now time.Time) (workdayResponse, error) {
	if err := q.InvalidateSnapshotFrom(ctx, asDate(date)); err != nil {
		return workdayResponse{}, err
	}
	day, err := q.CreateWorkday(ctx, asDate(date))
	if err != nil {
		return workdayResponse{}, err
	}
	if err := q.DeleteTimeEntriesForWorkday(ctx, day.ID); err != nil {
		return workdayResponse{}, err
	}
	for _, entry := range entries {
		entry.WorkdayID = day.ID
		if _, err := q.CreateTimeEntry(ctx, entry); err != nil {
			return workdayResponse{}, err
		}
	}
	if err := recalculate(ctx, q, now); err != nil {
		return workdayResponse{}, err
	}
	day, err = q.GetWorkday(ctx, asDate(date))
	if err != nil {
		return workdayResponse{}, err
	}
	saved, err := q.ListTimeEntriesForWorkday(ctx, day.ID)
	if err != nil {
		return workdayResponse{}, err
	}
	schedule, err := loadSchedule(ctx, q, date, date)
	if err != nil {
		return workdayResponse{}, err
	}
	return toWorkdayResponse(day, saved, schedule.isWorkday(date)), nil
}

func removeEntry(ctx context.Context, q db.WorklogQueries, id int64, now time.Time) error {
	if err := q.InvalidateSnapshot(ctx); err != nil {
		return err
	}
	count, err := q.DeleteTimeEntry(ctx, id)
	if err != nil {
		return err
	}
	if count == 0 {
		return httpapi.NotFound("Entry not found")
	}
	return recalculate(ctx, q, now)
}

func entriesByWorkday(ctx context.Context, q db.WorklogQueries, days []db.Workday) (map[int64][]db.TimeEntry, error) {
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

func toEntryResponse(entry db.TimeEntry, date time.Time) entryResponse {
	result := entryResponse{
		ID:    entry.ID,
		Type:  "standard",
		Date:  date.Format(time.DateOnly),
		Start: formatTimestamp(entry.StartTs),
		End:   formatTimestamp(entry.EndTs),
	}
	if entry.Type == correction {
		result.Type = "correction"
	}
	if entry.Duration.Valid {
		result.Duration = &entry.Duration.String
	}
	return result
}

func formatTimestamp(timestamp pgtype.Timestamp) *string {
	if !timestamp.Valid {
		return nil
	}
	value := timestamp.Time.Format("2006-01-02T15:04:05.999999999")
	return &value
}

type replaceEntriesRequest struct {
	Date    string          `json:"date"`
	Entries []*entryRequest `json:"entries"`
}

type entryRequest struct {
	Type     *string         `json:"type"`
	Start    *localTimestamp `json:"start"`
	End      *localTimestamp `json:"end"`
	Duration *string         `json:"duration"`
}

func (request replaceEntriesRequest) validate() (time.Time, []db.CreateTimeEntryParams, error) {
	date, err := time.Parse(time.DateOnly, request.Date)
	if err != nil {
		return time.Time{}, nil, httpapi.BadRequest("Invalid date; expected yyyy-MM-dd")
	}
	if request.Entries == nil {
		return time.Time{}, nil, httpapi.BadRequest("Entries must be an array")
	}
	entries := make([]db.CreateTimeEntryParams, 0, len(request.Entries))
	corrections := 0
	for _, entry := range request.Entries {
		if entry == nil || entry.Type == nil {
			return time.Time{}, nil, httpapi.BadRequest("Entry type is required")
		}
		validated, err := entry.validate(date)
		if err != nil {
			return time.Time{}, nil, err
		}
		if validated.Type == correction {
			corrections++
		}
		entries = append(entries, validated)
	}
	if corrections > 1 {
		return time.Time{}, nil, httpapi.BadRequest("Only one correction entry is allowed per day")
	}
	return date, entries, nil
}

func (entry entryRequest) validate(date time.Time) (db.CreateTimeEntryParams, error) {
	switch *entry.Type {
	case "standard":
		if entry.Start == nil {
			return db.CreateTimeEntryParams{}, httpapi.BadRequest("Standard entries require a start time")
		}
		start, end := entry.Start.timestamp(), entry.End.timestamp()
		if !dateOf(start.Time).Equal(date) || (end.Valid && !dateOf(end.Time).Equal(date)) {
			return db.CreateTimeEntryParams{}, httpapi.BadRequest("Entry timestamps must be on " + date.Format(time.DateOnly))
		}
		if end.Valid && end.Time.Before(start.Time) {
			return db.CreateTimeEntryParams{}, httpapi.BadRequest("Entry end time must not be before its start time")
		}
		return db.CreateTimeEntryParams{Type: standard, StartTs: start, EndTs: end}, nil
	case "correction":
		if entry.Duration == nil {
			return db.CreateTimeEntryParams{}, httpapi.BadRequest("Correction entries require a duration")
		}
		if _, ok := duration.Parse(*entry.Duration); !ok {
			return db.CreateTimeEntryParams{}, httpapi.BadRequest("Invalid correction duration: " + *entry.Duration)
		}
		return db.CreateTimeEntryParams{Type: correction, Duration: pgtype.Text{String: *entry.Duration, Valid: true}}, nil
	default:
		return db.CreateTimeEntryParams{}, httpapi.BadRequest("Unknown entry type: " + *entry.Type)
	}
}

type localTimestamp struct {
	time.Time
}

var localTimestampPattern = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}(:[0-9]{2}(\.[0-9]{1,9})?)?$`)

func (timestamp *localTimestamp) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	if !localTimestampPattern.MatchString(value) {
		return errors.New("expected an ISO local timestamp")
	}
	layout := "2006-01-02T15:04:05"
	if len(value) == len("2006-01-02T15:04") {
		layout = "2006-01-02T15:04"
	}
	parsed, err := time.Parse(layout, value)
	if err != nil {
		return err
	}
	timestamp.Time = parsed
	return nil
}

func (timestamp *localTimestamp) timestamp() pgtype.Timestamp {
	if timestamp == nil {
		return pgtype.Timestamp{}
	}
	return pgtype.Timestamp{Time: timestamp.Time, Valid: true}
}

func isOpen(entry db.TimeEntry) bool {
	return entry.Type == standard && entry.StartTs.Valid && !entry.EndTs.Valid
}
