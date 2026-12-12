package worklog

import (
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/dhoinka/clock-in/api-go/internal/duration"
	"github.com/dhoinka/clock-in/api-go/internal/httpapi"
	"github.com/jackc/pgx/v5/pgtype"
)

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

	for _, entry := range request.Entries {
		if entry == nil || entry.Type == nil {
			return time.Time{}, nil, httpapi.BadRequest("Entry type is required")
		}
		validated, err := entry.validate(date)
		if err != nil {
			return time.Time{}, nil, err
		}
		entries = append(entries, validated)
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
