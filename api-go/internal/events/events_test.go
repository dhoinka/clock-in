package events

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/httpapi"
	"github.com/dhoinka/clock-in/api-go/internal/testsupport/postgres"
	"github.com/dhoinka/clock-in/api-go/internal/worklog"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v5"
)

func TestInvalidRequests(t *testing.T) {
	e := testRouter(nil)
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
	pool := postgres.Open(t)
	e := testRouter(pool)
	checkpoint := createCheckpoint(t, pool)

	input := `{"id":999,"title":"Vacation","type":"vacation","start":"2026-09-10","end":"2026-09-12","status":"approved","allDay":false}`
	body := request(t, e, http.MethodPost, "/events", input, http.StatusOK)
	var event eventResponse
	decodeResponse(t, body, &event)
	if event.ID <= 0 || event.ID == 999 || event.Type != "vacation" || event.Status != "new" || !event.AllDay {
		t.Fatalf("unexpected created event %s", body)
	}
	assertCheckpoint(t, pool, pgtype.Int8{})

	var holidayID int64
	err := pool.QueryRow(t.Context(), `
		INSERT INTO event (title, type, status, start_date, end_date) VALUES ('Holiday', 'HOLIDAY', 'APPROVED', '2026-09-13', '2026-09-13')
		RETURNING id
	`).Scan(&holidayID)
	if err != nil {
		t.Fatal(err)
	}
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

	reinstateCheckpoint(t, pool, checkpoint)
	holidayPath := fmt.Sprintf("/events/%d", holidayID)
	request(t, e, http.MethodPut, holidayPath, input, http.StatusBadRequest)
	request(t, e, http.MethodDelete, holidayPath, "", http.StatusBadRequest)
	assertCheckpoint(t, pool, pgtype.Int8{Int64: checkpoint, Valid: true})

	if _, err := pool.Exec(t.Context(), "UPDATE event SET status = 'APPROVED' WHERE id = $1", event.ID); err != nil {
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
	assertCheckpoint(t, pool, pgtype.Int8{})

	reinstateCheckpoint(t, pool, checkpoint)
	if body := request(t, e, http.MethodDelete, path, "", http.StatusOK); body != "" {
		t.Fatalf("delete returned an unexpected body %s", body)
	}
	assertCheckpoint(t, pool, pgtype.Int8{})
	request(t, e, http.MethodPut, path, update, http.StatusNotFound)
	request(t, e, http.MethodDelete, path, "", http.StatusNotFound)
	body = request(t, e, http.MethodGet, "/events", "", http.StatusOK)
	decodeResponse(t, body, &events)
	if len(events) != 1 || events[0].ID != holidayID {
		t.Fatalf("unexpected event list after deletion %s", body)
	}
}

func TestHistoricalEventRecalculatesWorkdayBalance(t *testing.T) {
	pool := postgres.Open(t)
	e := testRouter(pool)
	worklog.Register(e, pool, time.UTC)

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

func testRouter(pool *pgxpool.Pool) *echo.Echo {
	e := httpapi.New(slog.New(slog.NewTextHandler(io.Discard, nil)), time.UTC)
	Register(e, pool)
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

func createCheckpoint(t *testing.T, pool *pgxpool.Pool) int64 {
	t.Helper()
	var id int64
	err := pool.QueryRow(t.Context(), "INSERT INTO workday (date) VALUES ('2026-09-12') RETURNING id").Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	reinstateCheckpoint(t, pool, id)
	return id
}

func reinstateCheckpoint(t *testing.T, pool *pgxpool.Pool, id int64) {
	t.Helper()
	_, err := pool.Exec(t.Context(), `
		INSERT INTO snapshot (id, workday_id) VALUES (1, $1)
		ON CONFLICT (id) DO UPDATE SET workday_id = EXCLUDED.workday_id
	`, id)
	if err != nil {
		t.Fatal(err)
	}
}

func assertCheckpoint(t *testing.T, pool *pgxpool.Pool, want pgtype.Int8) {
	t.Helper()
	var got pgtype.Int8
	if err := pool.QueryRow(t.Context(), "SELECT workday_id FROM snapshot WHERE id = 1").Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("snapshot workday_id = %+v, want %+v", got, want)
	}
}
