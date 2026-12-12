package holidays

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/dhoinka/clock-in/api-go/internal/testsupport"
	"github.com/jackc/pgx/v5"
)

const sample = `[
 {"Datum":"2026-01-01T00:00:00","Feiertag":{"Name":"National","Laender":[{},{},{},{},{},{},{},{},{},{},{},{},{},{},{},{}]}},
 {"Datum":"2026-06-04","Feiertag":{"Name":"Regional","Laender":[{"Abkuerzung":"BY"},{"Abkuerzung":"RP"}]}},
 {"Datum":"2026-03-08","Feiertag":{"Name":"Berlin","Laender":[{"Abkuerzung":"BE"}]}}
]`

func TestFetch(t *testing.T) {
	var body atomic.Value
	body.Store(sample)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/2026" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, body.Load())
	}))
	defer server.Close()
	events, err := fetch(t.Context(), server.URL+"/", 2026)
	if err != nil || len(events.Names) != 2 || events.Names[0] != "National" || events.Names[1] != "Regional" {
		t.Fatalf("events %v, error %v", events, err)
	}
	if len(events.Dates) != 2 || events.Dates[0].Time.Format(time.DateOnly) != "2026-01-01" || events.Dates[1].Time.Format(time.DateOnly) != "2026-06-04" {
		t.Fatalf("dates %v", events.Dates)
	}
	for _, invalid := range []string{"null", "[", sample + "garbage", strings.Replace(sample, "National", "", 1), strings.Replace(sample, "2026-01-01", "2025-01-01", 1)} {
		body.Store(invalid)
		if _, err := fetch(t.Context(), server.URL+"/", 2026); err == nil {
			t.Fatalf("accepted %s", invalid)
		}
	}
}

func TestImportRetriesAndInvalidatesSnapshot(t *testing.T) {
	ctx := t.Context()
	pool := testsupport.Postgres(t)
	_, err := pool.Exec(ctx, `INSERT INTO workday(date) VALUES ('2026-09-01');
 INSERT INTO snapshot(id,workday_id) SELECT 1,id FROM workday;
 INSERT INTO event(title,type,start_date) VALUES ('stale','HOLIDAY','2026-01-01'),('keep','OTHER','2026-01-01'),('prior','HOLIDAY','2025-01-01')`)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(http.StatusServiceUnavailable)
		case 2:
			fmt.Fprint(w, strings.Replace(sample, "Regional", strings.Repeat("x", 256), 1))
		default:
			fmt.Fprint(w, sample)
		}
	}))
	defer server.Close()
	q := db.New(pool)
	for range 2 {
		if err := importYear(ctx, q, server.URL+"/", 2026); err == nil {
			t.Fatal("expected import failure")
		}
		if loaded, err := q.HolidayYearLoaded(ctx, 2026); err != nil || loaded {
			t.Fatalf("failed import marked loaded: %v", err)
		}
		if _, err := q.GetSnapshotWorkday(ctx); err != nil {
			t.Fatal(err)
		}
		if events, err := q.ListEvents(ctx); err != nil || len(events) != 3 || events[1].Title.String != "stale" {
			t.Fatalf("failed import changed events %v %v", events, err)
		}
	}
	for range 2 {
		if err := importYear(ctx, q, server.URL+"/", 2026); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 3 {
		t.Fatalf("requests: %d", calls.Load())
	}
	if _, err := q.GetSnapshotWorkday(ctx); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("checkpoint survived: %v", err)
	}
	events, err := q.ListEvents(ctx)
	if err != nil || len(events) != 4 || events[0].Title.String != "prior" || events[1].Title.String != "keep" || events[2].Title.String != "National" || events[3].Title.String != "Regional" {
		t.Fatalf("events %v %v", events, err)
	}
	for _, e := range events[2:] {
		if !e.AllDay || e.Type.String != "HOLIDAY" || e.Status.String != "APPROVED" || !e.StartDate.Valid || e.StartDate != e.EndDate {
			t.Fatalf("bad event %+v", e)
		}
	}
}

func TestNextImport(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	today := time.Date(2026, time.March, 28, 3, 0, 0, 0, berlin)
	if got := nextImport(today.Add(-time.Minute)); !got.Equal(today) {
		t.Fatalf("expected today's import, got %v", got)
	}
	// The clocks move forward overnight. Keep the import at 03:00 local time.
	if got := nextImport(today); !got.Equal(today.Add(23 * time.Hour)) {
		t.Fatalf("expected tomorrow's import at 03:00, got %v", got)
	}
}
