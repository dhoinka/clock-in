package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
)

func BadRequest(message string) error { return echo.NewHTTPError(http.StatusBadRequest, message) }
func NotFound(message string) error   { return echo.NewHTTPError(http.StatusNotFound, message) }

func Decode[T any](c *echo.Context, dst *T) error {
	body := http.MaxBytesReader(c.Response(), c.Request().Body, 1<<20)
	decoder := json.NewDecoder(body)
	target := dst
	if err := decoder.Decode(&target); err != nil || target == nil {
		return BadRequest("Invalid JSON request body")
	}
	if err := decoder.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		return BadRequest("Invalid JSON request body")
	}
	return nil
}

type errorResponse struct {
	Timestamp string `json:"timestamp"`
	Status    int    `json:"status"`
	Error     string `json:"error"`
	Message   string `json:"message"`
}

func New(logger *slog.Logger, location *time.Location) *echo.Echo {
	e := echo.New()
	e.Logger = logger
	e.HTTPErrorHandler = func(c *echo.Context, err error) {
		if response, _ := echo.UnwrapResponse(c.Response()); response != nil && response.Committed {
			return
		}

		status := http.StatusInternalServerError
		message := "An unexpected error occurred"
		var panicErr *middleware.PanicStackError
		var statusErr echo.HTTPStatusCoder
		if !errors.As(err, &panicErr) && errors.As(err, &statusErr) {
			code := statusErr.StatusCode()
			if code >= 400 && code < 500 {
				status = code
				message = http.StatusText(code)
				var httpErr *echo.HTTPError
				if errors.As(err, &httpErr) && httpErr.Message != "" {
					message = httpErr.Message
				}
			}
		}
		if status == http.StatusInternalServerError {
			stack := debug.Stack()
			if panicErr != nil {
				err = panicErr.Err
				stack = panicErr.Stack
			}
			logger.ErrorContext(c.Request().Context(), "Unhandled request error",
				"method", c.Request().Method, "path", c.Request().URL.Path, "error", err, "stack", string(stack))
		}
		if writeErr := c.JSON(status, errorResponse{
			Timestamp: time.Now().In(location).Format("2006-01-02T15:04:05.999999999"),
			Status:    status,
			Error:     http.StatusText(status),
			Message:   message,
		}); writeErr != nil {
			logger.ErrorContext(c.Request().Context(), "Write error response", "error", writeErr)
		}
	}

	e.Use(middleware.RequestLoggerWithConfig(middleware.RequestLoggerConfig{
		HandleError: true,
		LogLatency:  true,
		LogMethod:   true,
		LogStatus:   true,
		LogValuesFunc: func(c *echo.Context, v middleware.RequestLoggerValues) error {
			path := c.Request().URL.Path
			message := fmt.Sprintf("%s %s → %d (%s)", v.Method, path, v.Status, v.Latency.Round(time.Microsecond))
			logger.InfoContext(c.Request().Context(), message,
				"method", v.Method, "path", path, "status", v.Status, "duration", v.Latency)
			return nil
		},
	}))
	e.Use(middleware.RecoverWithConfig(middleware.RecoverConfig{DisableStackAll: true}))
	return e
}
