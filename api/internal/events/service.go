package events

import (
	"context"
	"errors"
	"strings"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type Service struct{ store *db.Store }

func NewService(store *db.Store) *Service { return &Service{store: store} }

var (
	ErrNotFound = errors.New("Event not found")
	ErrReadOnly = errors.New("Holiday events are read-only")
)

func (s *Service) List(ctx context.Context, dates *db.ListEventsOverlappingParams) ([]db.Event, error) {
	if dates == nil {
		return s.store.ListEvents(ctx)
	}
	return s.store.ListEventsOverlapping(ctx, *dates)
}

func (s *Service) Create(ctx context.Context, input db.CreateEventParams) (db.Event, error) {
	if strings.EqualFold(input.Type.String, "HOLIDAY") {
		return db.Event{}, ErrReadOnly
	}
	input.Status = pgtype.Text{String: "NEW", Valid: true}
	input.AllDay = true
	var event db.Event
	err := s.store.WithTx(ctx, func(q *db.Queries) error {
		if err := q.InvalidateSnapshot(ctx); err != nil {
			return err
		}
		var err error
		event, err = q.CreateEvent(ctx, input)
		return err
	})
	return event, err
}

func (s *Service) Update(ctx context.Context, input db.UpdateEventParams) (db.Event, error) {
	if strings.EqualFold(input.Type.String, "HOLIDAY") {
		return db.Event{}, ErrReadOnly
	}
	input.AllDay = true
	var event db.Event
	err := s.store.WithTx(ctx, func(q *db.Queries) error {
		if err := checkEditableEvent(ctx, q, input.ID); err != nil {
			return err
		}
		if err := q.InvalidateSnapshot(ctx); err != nil {
			return err
		}
		var err error
		event, err = q.UpdateEvent(ctx, input)
		return err
	})
	return event, err
}

func (s *Service) Delete(ctx context.Context, id int64) error {
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		if err := checkEditableEvent(ctx, q, id); err != nil {
			return err
		}
		if err := q.InvalidateSnapshot(ctx); err != nil {
			return err
		}
		_, err := q.DeleteEvent(ctx, id)
		return err
	})
}

func checkEditableEvent(ctx context.Context, q *db.Queries, id int64) error {
	event, err := q.GetEvent(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if event.Type.String == "HOLIDAY" {
		return ErrReadOnly
	}
	return nil
}
