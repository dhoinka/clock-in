package worklog

import (
	"net/http"
	"slices"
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
			gross, balance, err := calculateDay(test.date, today, test.entries, true, schedule)
			if err != nil || gross != test.gross || balance != test.balance {
				t.Fatalf("gross %v, balance %v, error %v", gross, balance, err)
			}
		})
	}
}

func TestIncrementalBalancesMatchFullRebuild(t *testing.T) {
	t.Parallel()
	now := fixedTime(t, "2026-09-08T10:00:00Z")
	api, q := setupRoutes(t, func() time.Time { return now })
	ctx := t.Context()
	readDays := func() []db.Workday {
		t.Helper()
		days, err := q.ListWorkdays(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return days
	}
	refresh := func() {
		t.Helper()
		call(t, api, http.MethodGet, "/workdays/2026-09", "", http.StatusOK)
	}
	compare := func(date string, want time.Duration) {
		t.Helper()
		expectCheckpoint(t, q, date, want)
		incremental := readDays()
		if err := q.InvalidateSnapshot(ctx); err != nil {
			t.Fatal(err)
		}
		refresh()
		if full := readDays(); !slices.Equal(incremental, full) {
			t.Fatalf("%s: incremental days %+v differ from full rebuild %+v", date, incremental, full)
		}
		expectCheckpoint(t, q, date, want)
	}

	putDay(t, api, "2026-09-07", `[{"type":"standard","start":"2026-09-07T08:00","end":"2026-09-07T13:00"}]`)
	putDay(t, api, "2026-09-08", `[{"type":"standard","start":"2026-09-08T08:00"},{"type":"correction","duration":"1h"}]`)
	putDay(t, api, "2026-09-15", `[{"type":"correction","duration":"2h"}]`)
	now = now.Add(3 * time.Hour)
	refresh()
	compare("2026-09-08", -2*time.Hour)

	// The open shift rolls over first, followed by a blank workday.
	now = now.AddDate(0, 0, 1)
	refresh()
	compare("2026-09-09", -10*time.Hour)
	now = now.AddDate(0, 0, 1)
	refresh()
	compare("2026-09-10", -18*time.Hour)

	putDay(t, api, "2026-09-07", `[{"type":"standard","start":"2026-09-07T08:00","end":"2026-09-07T14:00"}]`)
	compare("2026-09-10", -17*time.Hour)
	days := readDays()
	if len(days) != 5 || days[4].Date.Time.Format(time.DateOnly) != "2026-09-15" || time.Duration(days[4].Balance.Int64) != -23*time.Hour {
		t.Fatalf("expected only the saved future projection at -23h, got %+v", days)
	}
}
