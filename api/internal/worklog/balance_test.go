package worklog

import (
	"testing"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestDailyBalance(t *testing.T) {
	monday := time.Date(2026, 9, 7, 0, 0, 0, 0, time.UTC)
	today := monday.AddDate(0, 0, 1)
	shift := db.TimeEntry{Type: standard,
		StartTs: pgtype.Timestamp{Time: monday.Add(8 * time.Hour), Valid: true},
		EndTs:   pgtype.Timestamp{Time: monday.Add(16 * time.Hour), Valid: true},
	}
	adjustment := db.TimeEntry{Type: correction, Duration: pgtype.Text{String: "1h", Valid: true}}
	holiday := db.Event{StartDate: asDate(monday), EndDate: asDate(monday)}
	for _, test := range []struct {
		name           string
		date           time.Time
		entries        []db.TimeEntry
		events         []db.Event
		gross, balance time.Duration
	}{
		{"missing shift", monday, nil, nil, 0, -8 * time.Hour},
		{"provisional day", today, nil, nil, 0, 0},
		{"holiday", monday, nil, []db.Event{holiday}, 0, 0},
		{"break and correction", monday, []db.TimeEntry{shift, adjustment}, nil, 450 * time.Minute, 30 * time.Minute},
		{"holiday shift", monday, []db.TimeEntry{shift}, []db.Event{holiday}, 450 * time.Minute, 450 * time.Minute},
	} {
		t.Run(test.name, func(t *testing.T) {
			schedule := schedule{workingDays: 31, workingHours: 8 * time.Hour, breakTime: 30 * time.Minute, events: test.events}
			gross, balance, err := calculateDay(test.date, today, test.entries, nil, schedule)
			if err != nil || gross != test.gross || balance != test.balance {
				t.Fatalf("gross %v, balance %v, error %v", gross, balance, err)
			}
		})
	}
}
