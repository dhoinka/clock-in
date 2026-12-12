package events

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/dhoinka/clock-in/api-go/internal/httpapi"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/labstack/echo/v5"
)

type handler struct {
	service *Service
}

func Register(e *echo.Echo, service *Service) {
	h := &handler{service: service}
	e.GET("/events", h.listEvents)
	e.POST("/events", h.createEvent)
	e.PUT("/events/:id", h.updateEvent)
	e.DELETE("/events/:id", h.deleteEvent)
}

type eventRequest struct {
	Title  string          `json:"title"`
	Type   string          `json:"type"`
	Start  string          `json:"start"`
	End    string          `json:"end"`
	AllDay json.RawMessage `json:"allDay"`
}

type eventResponse struct {
	ID     int64   `json:"id"`
	Title  *string `json:"title,omitempty"`
	Type   string  `json:"type"`
	Start  *string `json:"start,omitempty"`
	End    *string `json:"end,omitempty"`
	Status string  `json:"status"`
	AllDay bool    `json:"allDay"`
}

func toEventResponse(event db.Event) eventResponse {
	var title *string
	if event.Title.Valid {
		title = &event.Title.String
	}
	return eventResponse{
		ID:     event.ID,
		Title:  title,
		Type:   strings.ToLower(event.Type.String),
		Start:  formatDate(event.StartDate),
		End:    formatDate(event.EndDate),
		Status: strings.ToLower(event.Status.String),
		AllDay: event.AllDay,
	}
}

func formatDate(date pgtype.Date) *string {
	if !date.Valid {
		return nil
	}
	formatted := date.Time.Format(time.DateOnly)
	return &formatted
}

func eventDates(from, to string) (pgtype.Date, pgtype.Date, error) {
	start, err := time.Parse(time.DateOnly, from)
	if err != nil {
		return pgtype.Date{}, pgtype.Date{}, httpapi.BadRequest("Invalid event start date")
	}
	end, err := time.Parse(time.DateOnly, to)
	if err != nil {
		return pgtype.Date{}, pgtype.Date{}, httpapi.BadRequest("Invalid event end date")
	}
	if end.Before(start) {
		return pgtype.Date{}, pgtype.Date{}, httpapi.BadRequest("Event end date must not be before the start date")
	}
	return pgtype.Date{Time: start, Valid: true}, pgtype.Date{Time: end, Valid: true}, nil
}

func (request eventRequest) validate() (pgtype.Date, pgtype.Date, error) {
	if strings.TrimSpace(request.Title) == "" {
		return pgtype.Date{}, pgtype.Date{}, httpapi.BadRequest("Event title is required")
	}
	if utf8.RuneCountInString(request.Title) > 255 {
		return pgtype.Date{}, pgtype.Date{}, httpapi.BadRequest("Event title must be at most 255 characters")
	}
	switch request.Type {
	case "none", "vacation", "sick", "other":
	default:
		if strings.TrimSpace(request.Type) == "" {
			return pgtype.Date{}, pgtype.Date{}, httpapi.BadRequest("Event type is required")
		}
		return pgtype.Date{}, pgtype.Date{}, httpapi.BadRequest("Invalid event type")
	}
	if request.Start == "" {
		return pgtype.Date{}, pgtype.Date{}, httpapi.BadRequest("Event start date is required")
	}
	if request.End == "" {
		return pgtype.Date{}, pgtype.Date{}, httpapi.BadRequest("Event end date is required")
	}
	switch string(request.AllDay) {
	case "", "true", "false":
	default:
		return pgtype.Date{}, pgtype.Date{}, httpapi.BadRequest("Invalid event allDay value")
	}
	return eventDates(request.Start, request.End)
}

func (h *handler) listEvents(c *echo.Context) error {
	ctx := c.Request().Context()
	from, to := c.QueryParam("from"), c.QueryParam("to")

	var dates *db.ListEventsOverlappingParams
	if from != "" || to != "" {
		if from == "" || to == "" {
			return httpapi.BadRequest("Both from and to dates are required when filtering events")
		}
		start, end, err := eventDates(from, to)
		if err != nil {
			return err
		}
		dates = &db.ListEventsOverlappingParams{StartDate: start, EndDate: end}
	}
	events, err := h.service.List(ctx, dates)
	if err != nil {
		return err
	}

	result := make([]eventResponse, 0, len(events))
	for _, event := range events {
		result = append(result, toEventResponse(event))
	}
	return c.JSON(http.StatusOK, result)
}

func (h *handler) createEvent(c *echo.Context) error {
	var request eventRequest
	if err := httpapi.Decode(c, &request); err != nil {
		return err
	}
	start, end, err := request.validate()
	if err != nil {
		return err
	}

	event, err := h.service.Create(c.Request().Context(), db.CreateEventParams{
		Title:     pgtype.Text{String: request.Title, Valid: true},
		Type:      pgtype.Text{String: strings.ToUpper(request.Type), Valid: true},
		StartDate: start,
		EndDate:   end,
	})
	if err != nil {
		return eventError(err)
	}
	return c.JSON(http.StatusOK, toEventResponse(event))
}

func (h *handler) updateEvent(c *echo.Context) error {
	id, err := eventID(c)
	if err != nil {
		return err
	}
	var request eventRequest
	if err := httpapi.Decode(c, &request); err != nil {
		return err
	}
	start, end, err := request.validate()
	if err != nil {
		return err
	}

	event, err := h.service.Update(c.Request().Context(), db.UpdateEventParams{
		ID:        id,
		Title:     pgtype.Text{String: request.Title, Valid: true},
		Type:      pgtype.Text{String: strings.ToUpper(request.Type), Valid: true},
		StartDate: start,
		EndDate:   end,
	})
	if err != nil {
		return eventError(err)
	}
	return c.JSON(http.StatusOK, toEventResponse(event))
}

func (h *handler) deleteEvent(c *echo.Context) error {
	id, err := eventID(c)
	if err != nil {
		return err
	}

	if err := h.service.Delete(c.Request().Context(), id); err != nil {
		return eventError(err)
	}
	return c.NoContent(http.StatusOK)
}

func eventID(c *echo.Context) (int64, error) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return 0, httpapi.BadRequest("Invalid event id")
	}
	return id, nil
}

func eventError(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return httpapi.NotFound(err.Error())
	case errors.Is(err, ErrReadOnly):
		return httpapi.BadRequest(err.Error())
	default:
		return err
	}
}
