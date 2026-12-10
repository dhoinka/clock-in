package events

import (
	"context"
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
	"github.com/dhoinka/clock-in/api-go/internal/worklog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/labstack/echo/v5"
)

func TestInvalidRequests(t *testing.T) {
	e := testRouter(nil, nil)
	tests := []struct {
		method  string
		path    string
		body    string
		message string
	}{
		{http.MethodGet, "/events?from=2026-09-10", "", "Both from and to dates are required when filtering events"},
		{http.MethodGet, "/events?from=2026-09-11&to=2026-09-10", "", "Event end date must not be before the start date"},
		{http.MethodGet, "/events?from=2026-09-01&to=2026-09-31", "", "Invalid event end date"},
		{http.MethodPost, "/events", `{"title":"  ","type":"vacation"}`, "Event title is required"},
		{http.MethodPost, "/events", fmt.Sprintf(`{"title":%q,"type":"vacation"}`, strings.Repeat("ü", 256)), "Event title must be at most 255 characters"},
		{http.MethodPost, "/events", `{"title":"Vacation","type":" "}`, "Event type is required"},
		{http.MethodPost, "/events", `{"title":"Holiday","type":"holiday"}`, "Invalid event type"},
		{http.MethodPost, "/events", `{"title":"Vacation","type":"vacation","end":"2026-09-10"}`, "Event start date is required"},
		{http.MethodPost, "/events", `{"title":"Vacation","type":"vacation","start":"2026-09-10"}`, "Event end date is required"},
		{http.MethodPost, "/events", `{"title":"Vacation","type":"vacation","start":"2026-09-10","end":"2026-09-10","allDay":null}`, "Invalid event allDay value"},
		{http.MethodPut, "/events/invalid", "", "Invalid event id"},
	}
	for _, test := range tests {
		t.Run(test.message, func(t *testing.T) {
			body := request(t, e, test.method, test.path, test.body, http.StatusBadRequest)
			var response struct {
				Message string `json:"message"`
			}
			decodeResponse(t, body, &response)
			if response.Message != test.message {
				t.Fatalf("message = %q, want %q", response.Message, test.message)
			}
		})
	}
}

func TestEventMutationsAndInclusiveListing(t *testing.T) {
	store := memory.New()
	e := testRouter(store, store.WithWorklogTx)
	checkpoint := createCheckpoint(t, store)

	input := `{"id":999,"title":"Vacation","type":"vacation","start":"2026-09-10","end":"2026-09-12","status":"approved","allDay":false}`
	body := request(t, e, http.MethodPost, "/events", input, http.StatusOK)
	var event eventResponse
	decodeResponse(t, body, &event)
	if event.ID <= 0 || event.ID == 999 || event.Type != "vacation" || event.Status != "new" || !event.AllDay {
		t.Fatalf("unexpected created event %s", body)
	}
	assertCheckpoint(t, store, pgtype.Int8{})

	holidayDate := pgtype.Date{Time: time.Date(2026, 9, 13, 0, 0, 0, 0, time.UTC), Valid: true}
	holiday, err := store.CreateEvent(t.Context(), db.CreateEventParams{
		Title:     pgtype.Text{String: "Holiday", Valid: true},
		Type:      pgtype.Text{String: "HOLIDAY", Valid: true},
		Status:    pgtype.Text{String: "APPROVED", Valid: true},
		StartDate: holidayDate, EndDate: holidayDate, AllDay: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	holidayID := holiday.ID
	body = request(t, e, http.MethodGet, "/events?from=2026-09-12&to=2026-09-13", "", http.StatusOK)
	var events []eventResponse
	decodeResponse(t, body, &events)
	if len(events) != 2 || events[0].ID != event.ID || events[1].ID != holidayID ||
		events[1].Type != "holiday" || events[1].Status != "approved" || !events[1].AllDay {
		t.Fatalf("unexpected inclusive event list %s", body)
	}
	body = request(t, e, http.MethodGet, "/events?from=2026-09-14&to=2026-09-14", "", http.StatusOK)
	if strings.TrimSpace(body) != "[]" {
		t.Fatalf("empty event list = %s", body)
	}

	if err := store.AdvanceSnapshot(t.Context(), checkpoint); err != nil {
		t.Fatal(err)
	}
	holidayPath := fmt.Sprintf("/events/%d", holidayID)
	request(t, e, http.MethodPut, holidayPath, input, http.StatusBadRequest)
	request(t, e, http.MethodDelete, holidayPath, "", http.StatusBadRequest)
	assertCheckpoint(t, store, pgtype.Int8{Int64: checkpoint, Valid: true})

	// Seed a previously approved event; approval is not a user-facing mutation.
	if err := store.SetEventStatus(t.Context(), event.ID, pgtype.Text{String: "APPROVED", Valid: true}); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/events/%d", event.ID)
	update := `{"id":999,"title":"Leave","type":"sick","start":"2027-01-11","end":"2027-01-11","status":"new","allDay":false}`
	body = request(t, e, http.MethodPut, path, update, http.StatusOK)
	var changed eventResponse
	decodeResponse(t, body, &changed)
	if changed.ID != event.ID || changed.Type != "sick" || changed.Status != "approved" || !changed.AllDay ||
		changed.Title == nil || *changed.Title != "Leave" || changed.Start == nil || *changed.Start != "2027-01-11" {
		t.Fatalf("unexpected updated event %s", body)
	}
	assertCheckpoint(t, store, pgtype.Int8{})

	if err := store.AdvanceSnapshot(t.Context(), checkpoint); err != nil {
		t.Fatal(err)
	}
	if body := request(t, e, http.MethodDelete, path, "", http.StatusOK); body != "" {
		t.Fatalf("delete returned an unexpected body %s", body)
	}
	assertCheckpoint(t, store, pgtype.Int8{})
	request(t, e, http.MethodPut, path, update, http.StatusNotFound)
	request(t, e, http.MethodDelete, path, "", http.StatusNotFound)
	body = request(t, e, http.MethodGet, "/events", "", http.StatusOK)
	decodeResponse(t, body, &events)
	if len(events) != 1 || events[0].ID != holidayID {
		t.Fatalf("unexpected event list after deletion %s", body)
	}
}

func TestHistoricalEventRecalculatesWorkdayBalance(t *testing.T) {
	store := memory.New()
	e := testRouter(store, store.WithWorklogTx)
	worklog.Register(e, store, store.WithWorklogTx, time.UTC)

	now := time.Now().UTC()
	daysSinceMonday := (int(now.Weekday()) + 6) % 7
	monday := now.AddDate(0, 0, -daysSinceMonday-7)
	date := monday.Format(time.DateOnly)
	entries := fmt.Sprintf(`{"date":"%s","entries":[{"type":"standard","start":"%sT09:00:00","end":"%sT14:00:00"}]}`, date, date, date)
	request(t, e, http.MethodPut, "/entries", entries, http.StatusOK)
	monthPath := "/workdays/" + monday.Format("2006-01")
	assertWorkday(t, e, monthPath, date, "-3h", true)

	leave := fmt.Sprintf(`{"title":"Leave","type":"vacation","start":"%s","end":"%s"}`, date, date)
	body := request(t, e, http.MethodPost, "/events", leave, http.StatusOK)
	var event eventResponse
	decodeResponse(t, body, &event)
	assertWorkday(t, e, monthPath, date, "5h", false)

	path := fmt.Sprintf("/events/%d", event.ID)
	request(t, e, http.MethodDelete, path, "", http.StatusOK)
	assertWorkday(t, e, monthPath, date, "-3h", true)
}

func assertWorkday(t *testing.T, e *echo.Echo, monthPath, date, balance string, isWorkday bool) {
	t.Helper()
	body := request(t, e, http.MethodGet, monthPath, "", http.StatusOK)
	var days []struct {
		Date    string `json:"date"`
		Balance string `json:"balance"`
		Workday bool   `json:"workday"`
	}
	decodeResponse(t, body, &days)
	for _, day := range days {
		if day.Date != date {
			continue
		}
		if day.Balance != balance || day.Workday != isWorkday {
			t.Fatalf("%s = %+v, want balance %q and workday %v", date, day, balance, isWorkday)
		}
		return
	}
	t.Fatalf("no workday for %s in %s", date, body)
}

func testRouter(queries db.WorklogQueries, transact func(context.Context, func(db.WorklogQueries) error) error) *echo.Echo {
	e := httpapi.New(slog.New(slog.NewTextHandler(io.Discard, nil)), time.UTC)
	Register(e, queries, transact)
	return e
}

func request(t *testing.T, e *echo.Echo, method, path, body string, status int) string {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	e.ServeHTTP(res, req)
	if res.Code != status {
		t.Fatalf("%s %s got status %d, want %d, body %s", method, path, res.Code, status, res.Body)
	}
	return res.Body.String()
}

func decodeResponse(t *testing.T, body string, response any) {
	t.Helper()
	if err := json.Unmarshal([]byte(body), response); err != nil {
		t.Fatalf("decode response %q: %v", body, err)
	}
}

func createCheckpoint(t *testing.T, store db.WorklogQueries) int64 {
	t.Helper()
	day, err := store.CreateWorkday(t.Context(), pgtype.Date{Time: time.Date(2026, 9, 12, 0, 0, 0, 0, time.UTC), Valid: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AdvanceSnapshot(t.Context(), day.ID); err != nil {
		t.Fatal(err)
	}
	return day.ID
}

func assertCheckpoint(t *testing.T, store db.WorklogQueries, want pgtype.Int8) {
	t.Helper()
	day, err := store.GetSnapshotWorkday(t.Context())
	if !want.Valid {
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("expected no checkpoint, got %+v and %v", day, err)
		}
		return
	}
	if err != nil || day.ID != want.Int64 {
		t.Fatalf("expected checkpoint %d, got %+v and %v", want.Int64, day, err)
	}
}
