package settings

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/dhoinka/clock-in/api-go/internal/duration"
	"github.com/dhoinka/clock-in/api-go/internal/httpapi"
	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v5"
)

type settingsDTO struct {
	WorkingHours string `json:"workingHours"`
	BreakTime    string `json:"breakTime"`
	WorkingDays  int64  `json:"workingDays"`
}

type settingsRequest struct {
	WorkingHours string `json:"workingHours"`
	BreakTime    string `json:"breakTime"`
	WorkingDays  *int64 `json:"workingDays"`
}

func toSettingsDTO(setting db.Setting) settingsDTO {
	return settingsDTO{
		WorkingHours: duration.Format(time.Duration(setting.WorkingHours)),
		BreakTime:    duration.Format(time.Duration(setting.BreakTime)),
		WorkingDays:  setting.WorkingDays,
	}
}

func (h *handler) getSettings(c *echo.Context) error {
	setting, err := Current(c.Request().Context(), h.queries)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, toSettingsDTO(setting))
}

func (h *handler) updateSettings(c *echo.Context) error {
	var request settingsRequest
	if err := httpapi.Decode(c, &request); err != nil {
		return err
	}
	workingHours, valid := duration.Parse(request.WorkingHours)
	if !valid {
		return httpapi.BadRequest("Invalid working hours")
	}
	breakTime, valid := duration.Parse(request.BreakTime)
	if !valid {
		return httpapi.BadRequest("Invalid break time")
	}
	if request.WorkingDays == nil {
		return httpapi.BadRequest("Working days are required")
	}

	ctx := c.Request().Context()
	var setting db.Setting
	err := h.transact(ctx, func(queries db.WorklogQueries) error {
		current, err := Current(ctx, queries)
		if err != nil {
			return err
		}
		update := db.UpdateSettingParams{
			WorkingHours: int64(workingHours),
			BreakTime:    int64(breakTime),
			WorkingDays:  *request.WorkingDays,
		}
		if current.WorkingHours == update.WorkingHours && current.BreakTime == update.BreakTime && current.WorkingDays == update.WorkingDays {
			setting = current
			return nil
		}
		if err := queries.InvalidateSnapshot(ctx); err != nil {
			return err
		}
		setting, err = queries.UpdateSetting(ctx, update)
		return err
	})
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, toSettingsDTO(setting))
}

type handler struct {
	queries  db.WorklogQueries
	transact func(context.Context, func(db.WorklogQueries) error) error
}

func Register(e *echo.Echo, queries db.WorklogQueries, transact func(context.Context, func(db.WorklogQueries) error) error) {
	h := handler{queries: queries, transact: transact}
	e.GET("/settings", h.getSettings)
	e.PUT("/settings", h.updateSettings)
}

// Current initializes the default settings when the singleton is absent.
func Current(ctx context.Context, q db.WorklogQueries) (db.Setting, error) {
	setting, err := q.GetStoredSetting(ctx)
	if !errors.Is(err, pgx.ErrNoRows) {
		return setting, err
	}
	if err := q.EnsureSetting(ctx); err != nil {
		return db.Setting{}, err
	}
	return q.GetStoredSetting(ctx)
}
