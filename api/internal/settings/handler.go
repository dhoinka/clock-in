package settings

import (
	"net/http"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/dhoinka/clock-in/api-go/internal/duration"
	"github.com/dhoinka/clock-in/api-go/internal/httpapi"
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
	setting, err := h.service.Get(c.Request().Context())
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

	update := db.UpdateSettingParams{
		WorkingHours: int64(workingHours),
		BreakTime:    int64(breakTime),
		WorkingDays:  *request.WorkingDays,
	}
	setting, err := h.service.Update(c.Request().Context(), update)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, toSettingsDTO(setting))
}

type handler struct {
	service *Service
}

func Register(e *echo.Echo, service *Service) {
	h := handler{service: service}
	e.GET("/settings", h.getSettings)
	e.PUT("/settings", h.updateSettings)
}
