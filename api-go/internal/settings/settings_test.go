package settings

import (
	"context"
	"encoding/json"
	"errors"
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
	"github.com/labstack/echo/v5"
)

func TestInvalidSettings(t *testing.T) {
	e := testRouter(nil, nil)
	tests := []struct {
		method  string
		path    string
		body    string
		message string
	}{
		{http.MethodPut, "/settings", `{"workingHours":"8","breakTime":"30m","workingDays":31}`, "Invalid working hours"},
		{http.MethodPut, "/settings", `{"workingHours":"8h","breakTime":"30","workingDays":31}`, "Invalid break time"},
		{http.MethodPut, "/settings", `{"workingHours":"8h","breakTime":"30m"}`, "Working days are required"},
	}
	for _, test := range tests {
		t.Run(test.message, func(t *testing.T) {
			var response struct {
				Message string `json:"message"`
			}
			body := request(t, e, test.method, test.path, test.body, http.StatusBadRequest)
			decodeResponse(t, body, &response)
			if response.Message != test.message {
				t.Fatalf("message = %q, want %q", response.Message, test.message)
			}
		})
	}
}

func TestSettingsSingletonAndCheckpointInvalidation(t *testing.T) {
	store := memory.New()
	e := testRouter(store, store.WithWorklogTx)
	checkpoint := createCheckpoint(t, store)

	body := request(t, e, http.MethodGet, "/settings", "", http.StatusOK)
	var setting settingsDTO
	decodeResponse(t, body, &setting)
	original := settingsDTO{WorkingHours: "8h", BreakTime: "30m", WorkingDays: 31}
	if setting != original {
		t.Fatalf("unexpected defaults %s", body)
	}
	assertCheckpoint(t, store, pgtype.Int8{Int64: checkpoint, Valid: true})

	request(t, e, http.MethodPut, "/settings", body, http.StatusOK)
	assertCheckpoint(t, store, pgtype.Int8{Int64: checkpoint, Valid: true})

	update := `{"workingHours":"7h 30m","breakTime":"45m","workingDays":3}`
	body = request(t, e, http.MethodPut, "/settings", update, http.StatusOK)
	decodeResponse(t, body, &setting)
	want := settingsDTO{WorkingHours: "7h 30m", BreakTime: "45m", WorkingDays: 3}
	if setting != want {
		t.Fatalf("unexpected update response %s", body)
	}
	assertCheckpoint(t, store, pgtype.Int8{})

	body = request(t, e, http.MethodGet, "/settings", "", http.StatusOK)
	decodeResponse(t, body, &setting)
	if setting != want {
		t.Fatalf("unexpected settings after read %s", body)
	}

	stored, err := store.GetStoredSetting(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if stored.WorkingHours != int64(7*time.Hour+30*time.Minute) || stored.BreakTime != int64(45*time.Minute) {
		t.Fatalf("unexpected stored nanoseconds %d, %d", stored.WorkingHours, stored.BreakTime)
	}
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
