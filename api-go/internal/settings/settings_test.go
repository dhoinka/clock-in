package settings

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/httpapi"
	"github.com/dhoinka/clock-in/api-go/internal/testsupport/postgres"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v5"
)

func TestInvalidSettings(t *testing.T) {
	e := testRouter(nil)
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
	pool := postgres.Open(t)
	e := testRouter(pool)
	checkpoint := createCheckpoint(t, pool)

	body := request(t, e, http.MethodGet, "/settings", "", http.StatusOK)
	var setting settingsDTO
	decodeResponse(t, body, &setting)
	original := settingsDTO{WorkingHours: "8h", BreakTime: "30m", WorkingDays: 31}
	if setting != original {
		t.Fatalf("unexpected defaults %s", body)
	}
	assertCheckpoint(t, pool, pgtype.Int8{Int64: checkpoint, Valid: true})

	request(t, e, http.MethodPut, "/settings", body, http.StatusOK)
	assertCheckpoint(t, pool, pgtype.Int8{Int64: checkpoint, Valid: true})

	update := `{"workingHours":"7h 30m","breakTime":"45m","workingDays":3}`
	body = request(t, e, http.MethodPut, "/settings", update, http.StatusOK)
	decodeResponse(t, body, &setting)
	want := settingsDTO{WorkingHours: "7h 30m", BreakTime: "45m", WorkingDays: 3}
	if setting != want {
		t.Fatalf("unexpected update response %s", body)
	}
	assertCheckpoint(t, pool, pgtype.Int8{})

	body = request(t, e, http.MethodGet, "/settings", "", http.StatusOK)
	decodeResponse(t, body, &setting)
	if setting != want {
		t.Fatalf("unexpected settings after read %s", body)
	}

	var hours, breakTime int64
	err := pool.QueryRow(t.Context(), "SELECT working_hours, break_time FROM setting WHERE id = 1").Scan(&hours, &breakTime)
	if err != nil {
		t.Fatal(err)
	}
	if hours != int64(7*time.Hour+30*time.Minute) || breakTime != int64(45*time.Minute) {
		t.Fatalf("unexpected stored nanoseconds %d, %d", hours, breakTime)
	}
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
