package worklog

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/dhoinka/clock-in/api-go/internal/httpapi"
	"github.com/dhoinka/clock-in/api-go/internal/testsupport/memory"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestHistoricalEntriesRecalculateAndAdvanceCheckpoint(t *testing.T) {
	t.Parallel()
	api, queries := setupRoutes(t, func() time.Time { return fixedTime(t, "2026-09-08T12:00:00Z") })
	putDay(t, api, "2026-09-07", `[{"type":"standard","start":"2026-09-07T08:00","end":"2026-09-07T16:00"}]`)
	today := putDay(t, api, "2026-09-08", `[
		{"type":"standard","start":"2026-09-08T08:00","end":"2026-09-08T12:00"},
		{"type":"standard","start":"2026-09-08T12:00","end":"2026-09-08T16:00"}
	]`)
	expectDayTotals(t, today, "8h", "-30m")
	expectCheckpoint(t, queries, "2026-09-08", -30*time.Minute)

	response := call(t, api, http.MethodPut, "/entries", `{"date":"2026-09-07","entries":[{"type":"standard","start":"2026-09-07T12:00","end":"2026-09-07T08:00"}]}`, http.StatusBadRequest)
	if !strings.Contains(response, "Entry end time must not be before its start time") {
		t.Fatalf("expected validation error, got %s", response)
	}
	expectCheckpoint(t, queries, "2026-09-08", -30*time.Minute)

	edited := putDay(t, api, "2026-09-07", `[{"type":"standard","start":"2026-09-07T08:00:00","end":"2026-09-07T15:00:00"}]`)
	expectDayTotals(t, edited, "6h 30m", "-1h 30m")
	expectCheckpoint(t, queries, "2026-09-08", -90*time.Minute)
	status := decode[statusResponse](t, call(t, api, http.MethodGet, "/status", "", http.StatusOK))
	if status != (statusResponse{Gross: "8h", Balance: "-1h 30m"}) {
		t.Fatalf("unexpected current status: %+v", status)
	}

	edited = putDay(t, api, "2026-09-08", `[]`)
	expectDayTotals(t, edited, "0m", "-1h 30m")
	expectCheckpoint(t, queries, "2026-09-08", -90*time.Minute)

	entries := decode[[]entryResponse](t, call(t, api, http.MethodGet, "/entries?type=standard", "", http.StatusOK))
	if len(entries) != 1 || entries[0].Date != "2026-09-07" {
		t.Fatalf("unexpected standard entries: %+v", entries)
	}
	entryPath := fmt.Sprintf("/entries/%d", entries[0].ID)
	if body := call(t, api, http.MethodDelete, entryPath, "", http.StatusOK); body != "" {
		t.Fatalf("unexpected delete response: %q", body)
	}
	expectCheckpoint(t, queries, "2026-09-08", -8*time.Hour)
	call(t, api, http.MethodDelete, entryPath, "", http.StatusNotFound)
	expectCheckpoint(t, queries, "2026-09-08", -8*time.Hour)
	call(t, api, http.MethodDelete, "/workdays", "", http.StatusOK)
	if _, err := queries.GetSnapshotWorkday(t.Context()); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("delete all left a checkpoint: %v", err)
	}
}

func TestClockActionUsesLocalTimeAndPreservesCorrectionEntry(t *testing.T) {
	t.Parallel()
	now := fixedTime(t, "2026-09-08T06:00:00Z")
	api, _ := setupRoutes(t, func() time.Time { return now })
	putDay(t, api, "2026-09-08", `[{"type":"correction","duration":"-1h"}]`)
	clockIn := decode[statusResponse](t, call(t, api, http.MethodPost, "/status", "{}", http.StatusOK))
	if clockIn != (statusResponse{CheckedIn: true, Gross: "0m", Balance: "-1h"}) {
		t.Fatalf("unexpected check-in status: %+v", clockIn)
	}
	now = now.Add(7 * time.Hour)
	clockOut := decode[statusResponse](t, call(t, api, http.MethodPost, "/status", "{}", http.StatusOK))
	if clockOut != (statusResponse{Gross: "6h 30m", Balance: "-2h 30m"}) {
		t.Fatalf("unexpected check-out status: %+v", clockOut)
	}
	entries := decode[[]entryResponse](t, call(t, api, http.MethodGet, "/entries", "", http.StatusOK))
	if len(entries) != 1 || entries[0].Start == nil || *entries[0].Start != "2026-09-08T08:00:00" ||
		entries[0].End == nil || *entries[0].End != "2026-09-08T15:00:00" {
		t.Fatalf("unexpected local timestamps: %+v", entries)
	}
	corrections := decode[[]entryResponse](t, call(t, api, http.MethodGet, "/entries?type=correction", "", http.StatusOK))
	if len(corrections) != 1 || corrections[0].Duration == nil || *corrections[0].Duration != "-1h" || corrections[0].End != nil {
		t.Fatalf("unexpected correction entries: %+v", corrections)
	}
}

func TestMonthIncludesEveryDateAndUsesStoredEvents(t *testing.T) {
	t.Parallel()
	api, queries := setupRoutes(t, func() time.Time { return fixedTime(t, "2026-09-08T12:00:00Z") })
	start := asDate(fixedTime(t, "2026-09-10T00:00:00Z"))
	end := asDate(fixedTime(t, "2026-09-11T00:00:00Z"))
	if _, err := queries.CreateEvent(t.Context(), db.CreateEventParams{
		Title:     pgtype.Text{String: "Regional holiday", Valid: true},
		Type:      pgtype.Text{String: "HOLIDAY", Valid: true},
		Status:    pgtype.Text{String: "APPROVED", Valid: true},
		StartDate: start,
		EndDate:   end,
		AllDay:    true,
	}); err != nil {
		t.Fatal(err)
	}
	listed := decode[[]workdayResponse](t, call(t, api, http.MethodGet, "/workdays", "", http.StatusOK))
	if len(listed) != 30 {
		t.Fatalf("expected 30 dates in September, got %d", len(listed))
	}
	for i, day := range listed {
		want := fmt.Sprintf("2026-09-%02d", i+1)
		if day.Date != want || day.Entries == nil {
			t.Fatalf("unexpected workday at position %d: %+v", i, day)
		}
	}
	if listed[8].Gross != nil || !listed[8].Workday || listed[9].Workday || listed[10].Workday || listed[11].Workday {
		t.Fatalf("unexpected classifications for September 9–12: %+v", listed[8:12])
	}
	call(t, api, http.MethodGet, "/workdays/2026-13", "", http.StatusBadRequest)
}

func TestSimultaneousClockActionsUseTransactionBoundary(t *testing.T) {
	t.Parallel()
	now := fixedTime(t, "2026-09-08T06:00:00Z")
	api, _ := setupRoutes(t, func() time.Time { return now })
	start := make(chan struct{})
	responses := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() {
			<-start
			response := httptest.NewRecorder()
			request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/status", nil)
			api.ServeHTTP(response, request)
			responses <- response
		}()
	}
	close(start)
	checkedIn := 0
	for range 2 {
		response := <-responses
		if response.Code != http.StatusOK {
			t.Fatalf("clock action failed: %s", response.Body)
		}
		if decode[statusResponse](t, response.Body.String()).CheckedIn {
			checkedIn++
		}
	}
	entries := decode[[]entryResponse](t, call(t, api, http.MethodGet, "/entries", "", http.StatusOK))
	if checkedIn != 1 || len(entries) != 1 || entries[0].End == nil {
		t.Fatalf("expected one check-in and one check-out on a single entry, got %d check-ins and %+v", checkedIn, entries)
	}
}

func TestRolloverChargesBlankAndOpenDaysAndKeepsFutureBookingsProjected(t *testing.T) {
	t.Parallel()
	now := fixedTime(t, "2026-09-07T12:00:00Z")
	api, queries := setupRoutes(t, func() time.Time { return now })
	putDay(t, api, "2026-09-07", `[{"type":"standard","start":"2026-09-07T08:00"}]`)
	putDay(t, api, "2026-09-10", `[
		{"type":"standard","start":"2026-09-10T08:00","end":"2026-09-10T12:00"},
		{"type":"standard","start":"2026-09-10T12:00","end":"2026-09-10T16:00"}
	]`)
	expectCheckpoint(t, queries, "2026-09-07", 0)

	now = now.AddDate(0, 0, 1)
	workdays := decode[[]workdayResponse](t, call(t, api, http.MethodGet, "/workdays/2026-09", "", http.StatusOK))
	expectDayTotals(t, workdays[6], "0m", "-8h")
	expectDayTotals(t, workdays[7], "0m", "-8h")
	expectDayTotals(t, workdays[9], "8h", "-8h")
	expectCheckpoint(t, queries, "2026-09-08", -8*time.Hour)

	now = now.AddDate(0, 0, 1)
	workdays = decode[[]workdayResponse](t, call(t, api, http.MethodGet, "/workdays/2026-09", "", http.StatusOK))
	expectDayTotals(t, workdays[7], "0m", "-16h")
	expectDayTotals(t, workdays[8], "0m", "-16h")
	expectDayTotals(t, workdays[9], "8h", "-16h")
	expectCheckpoint(t, queries, "2026-09-09", -16*time.Hour)
}

func setupRoutes(t *testing.T, now func() time.Time) (http.Handler, db.WorklogQueries) {
	t.Helper()
	store := memory.New()
	location, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	e := httpapi.New(logger, location)
	registerRoutes(e, routes{queries: store, transact: store.WithWorklogTx, location: location, now: now})
	return e, store
}

func fixedTime(t *testing.T, value string) time.Time {
	t.Helper()
	result, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func call(t *testing.T, api http.Handler, method, path, body string, status int) string {
	t.Helper()
	response := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	api.ServeHTTP(response, request)
	if response.Code != status {
		t.Fatalf("%s %s: got status %d, want %d; body %s", method, path, response.Code, status, response.Body)
	}
	return response.Body.String()
}

func putDay(t *testing.T, api http.Handler, date, entries string) workdayResponse {
	t.Helper()
	return decode[workdayResponse](t, call(t, api, http.MethodPut, "/entries", fmt.Sprintf(`{"date":%q,"entries":%s}`, date, entries), http.StatusOK))
}

func decode[T any](t *testing.T, body string) T {
	t.Helper()
	var result T
	if err := json.Unmarshal([]byte(body), &result); err != nil {
		t.Fatalf("decode response %s: %v", body, err)
	}
	return result
}

func expectDayTotals(t *testing.T, day workdayResponse, gross, balance string) {
	t.Helper()
	if day.Gross == nil || *day.Gross != gross || day.Balance == nil || *day.Balance != balance {
		t.Fatalf("%s: expected gross %q and balance %q, got %s and %s", day.Date, gross, balance, stringValue(day.Gross), stringValue(day.Balance))
	}
}

func stringValue(value *string) string {
	if value == nil {
		return "<absent>"
	}
	return *value
}

func expectCheckpoint(t *testing.T, queries db.WorklogQueries, date string, balance time.Duration) {
	t.Helper()
	checkpoint, err := queries.GetSnapshotWorkday(t.Context())
	if err != nil {
		t.Fatalf("read checkpoint: %v", err)
	}
	if !checkpoint.Balance.Valid || checkpoint.Balance.Int64 != int64(balance) || checkpoint.Date.Time.Format(time.DateOnly) != date {
		t.Fatalf("expected checkpoint %s with balance %v, got %s with balance %v", date, balance, checkpoint.Date.Time, time.Duration(checkpoint.Balance.Int64))
	}
}
