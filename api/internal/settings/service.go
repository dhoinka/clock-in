package settings

import (
	"context"
	"errors"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/jackc/pgx/v5"
)

type Service struct{ store *db.Store }

func NewService(store *db.Store) *Service { return &Service{store: store} }

// Current also runs inside worklog transactions when loading a schedule.
func Current(ctx context.Context, q *db.Queries) (db.Setting, error) {
	setting, err := q.GetStoredSetting(ctx)
	if !errors.Is(err, pgx.ErrNoRows) {
		return setting, err
	}
	if err := q.EnsureSetting(ctx); err != nil {
		return db.Setting{}, err
	}
	return q.GetStoredSetting(ctx)
}

func (s *Service) Get(ctx context.Context) (db.Setting, error) {
	var setting db.Setting
	err := s.store.WithTx(ctx, func(q *db.Queries) error {
		var err error
		setting, err = Current(ctx, q)
		return err
	})
	return setting, err
}

func (s *Service) Update(ctx context.Context, update db.UpdateSettingParams) (db.Setting, error) {
	var result db.Setting
	err := s.store.WithTx(ctx, func(q *db.Queries) error {
		current, err := Current(ctx, q)
		if err != nil {
			return err
		}
		if current.WorkingHours == update.WorkingHours && current.BreakTime == update.BreakTime && current.WorkingDays == update.WorkingDays {
			result = current
			return nil
		}
		if err := q.InvalidateSnapshot(ctx); err != nil {
			return err
		}
		result, err = q.UpdateSetting(ctx, update)
		return err
	})
	return result, err
}
