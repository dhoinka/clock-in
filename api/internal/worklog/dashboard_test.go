package worklog

import (
	"net/http"
	"testing"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestForecast(t *testing.T) {
	start := fixedTime(t, "2026-09-07T08:30:00Z")
	shift := db.TimeEntry{Type: standard, StartTs: pgtype.Timestamp{Time: start, Valid: true}}
	s := schedule{workingDays: 31, workingHours: 8 * time.Hour, breakTime: 30 * time.Minute}
	for _, tc := range []struct {
		minutes                      int
		remaining, pending, deducted string
		progress                     int
	}{
		{300, "3h", "30m", "0m", 63},
		{360, "2h", "30m", "0m", 75},
		{390, "2h", "0m", "30m", 75},
		{509, "1m", "0m", "30m", 99},
	} {
		d := forecast([]db.TimeEntry{shift}, start.Add(time.Duration(tc.minutes)*time.Minute), s)
		if d.ExpectedCheckout == nil || *d.ExpectedCheckout != "2026-09-07T17:00:00" || d.RemainingWork != tc.remaining || d.PendingBreak != tc.pending || d.DeductedBreak != tc.deducted || d.Progress != tc.progress {
			t.Errorf("after %d minutes: %+v", tc.minutes, d)
		}
	}
	shift.EndTs = pgtype.Timestamp{Time: start.Add(4 * time.Hour), Valid: true}
	d := forecast([]db.TimeEntry{shift}, start.Add(5*time.Hour), s)
	if d.ExpectedCheckout == nil || *d.ExpectedCheckout != "2026-09-07T17:30:00" || d.PendingBreak != "0m" {
		t.Fatalf("split day: %+v", d)
	}
	if late := forecast(nil, start.Add(10*time.Hour), s); late.ExpectedCheckout != nil {
		t.Fatal("forecast crossed midnight")
	}
	s.workingHours = 6 * time.Hour
	if d := forecast(nil, start, s); d.PendingBreak != "0m" || d.ExpectedCheckout == nil || *d.ExpectedCheckout != "2026-09-07T14:30:00" {
		t.Fatalf("six-hour target: %+v", d)
	}
	s.events = []db.Event{{StartDate: asDate(dateOf(start)), EndDate: asDate(dateOf(start))}}
	if d := forecast(nil, start, s); d.Target != "0m" || d.ExpectedCheckout != nil {
		t.Fatalf("event: %+v", d)
	}
}

func TestDashboardRolloverAndRepair(t *testing.T) {
	now := fixedTime(t, "2026-09-07T06:30:00Z")
	api, q := setupRoutes(t, func() time.Time { return now })
	get := func() Dashboard {
		return decode[statusResponse](t, call(t, api, http.MethodGet, "/status", "", http.StatusOK)).Dashboard
	}
	if d := get(); d.ExpectedCheckout == nil || *d.ExpectedCheckout != "2026-09-07T17:00:00" || d.MissingCheckout != nil {
		t.Fatalf("first visit: %+v", d)
	}
	call(t, api, http.MethodPost, "/status", "{}", http.StatusOK)
	now = now.Add(24 * time.Hour)
	d := get()
	if d.MissingCheckout == nil || d.MissingCheckout.Date != "2026-09-07" || d.MissingCheckout.Start != "2026-09-07T08:30:00" || d.MissingCheckout.DateCount != 1 || d.OvertimeBalance != "-8h" {
		t.Fatalf("rollover: %+v", d)
	}
	expectCheckpoint(t, q, "2026-09-08", -8*time.Hour)
	putDay(t, api, "2026-09-07", `[{"type":"standard","start":"2026-09-07T08:30","end":"2026-09-07T17:30"}]`)
	if d := get(); d.MissingCheckout != nil || d.OvertimeBalance != "+30m" || d.BalanceThrough != "2026-09-07" {
		t.Fatalf("repair: %+v", d)
	}
	expectCheckpoint(t, q, "2026-09-08", 30*time.Minute)
}
