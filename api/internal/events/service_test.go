package events

import (
	"errors"
	"testing"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestServiceRejectsUserManagedHolidays(t *testing.T) {
	service := NewService(nil)
	holiday := pgtype.Text{String: "HOLIDAY", Valid: true}
	if _, err := service.Create(t.Context(), db.CreateEventParams{Type: holiday}); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("create: %v", err)
	}
	if _, err := service.Update(t.Context(), db.UpdateEventParams{Type: holiday}); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("update: %v", err)
	}
}
