package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
)

func TestErrorResponses(t *testing.T) {
	var logs bytes.Buffer
	e := New(slog.New(slog.NewTextHandler(&logs, nil)), time.UTC)
	e.GET("/conflict", func(c *echo.Context) error { return echo.NewHTTPError(http.StatusConflict, "Already exists") })
	e.GET("/internal", func(c *echo.Context) error { return errors.New("private database detail") })
	e.GET("/panic", func(c *echo.Context) error { panic("private panic detail") })

	tests := []struct {
		path    string
		status  int
		message string
	}{
		{"/missing", http.StatusNotFound, "Not Found"},
		{"/conflict", http.StatusConflict, "Already exists"},
		{"/internal", http.StatusInternalServerError, "An unexpected error occurred"},
		{"/panic", http.StatusInternalServerError, "An unexpected error occurred"},
	}
	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			e.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, test.path, nil))
			var body errorResponse
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if recorder.Code != test.status || body.Status != test.status || body.Message != test.message ||
				body.Error != http.StatusText(test.status) {
				t.Fatalf("HTTP %d: %+v", recorder.Code, body)
			}
		})
	}
	for _, detail := range []string{"private database detail", "private panic detail", "stack="} {
		if !strings.Contains(logs.String(), detail) {
			t.Errorf("log missing %q", detail)
		}
	}
}

func TestDecodeRequiresOneJSONBody(t *testing.T) {
	for _, body := range []string{"", "null", "{} {}", `{"title":42}`, `{"title":"ok"}`} {
		t.Run(body, func(t *testing.T) {
			c := echo.NewContext(httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)), httptest.NewRecorder())
			var input struct{ Title string }
			err := Decode(c, &input)
			if body == `{"title":"ok"}` {
				if err != nil || input.Title != "ok" {
					t.Fatalf("input = %+v, error = %v", input, err)
				}
			} else if err == nil {
				t.Fatal("invalid body was accepted")
			}
		})
	}
}
