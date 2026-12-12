package holidays

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const provider = "https://www.spiketime.de/feiertagapi/feiertage/"

func Import(ctx context.Context, pool *pgxpool.Pool) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	current := time.Now().Year()
	first := current
	day, err := db.New(pool).FirstWorkdayDate(ctx)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		slog.Warn("Could not check worklog history", "error", err)
	} else if day.Valid {
		first = min(current, day.Time.Year())
	}
	for year := current + 1; year >= first && ctx.Err() == nil; year-- {
		if err := importYear(ctx, pool, provider, year); err != nil {
			slog.Warn("Holiday import failed, will retry at startup", "year", year, "error", err)
		}
	}
}

func importYear(ctx context.Context, pool *pgxpool.Pool, url string, year int) error {
	loaded, err := db.New(pool).HolidayYearLoaded(ctx, int32(year))
	if err != nil || loaded {
		return err
	}
	events, err := fetch(ctx, url, year)
	if err != nil {
		return err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	q := db.New(tx)
	count, err := q.ClaimHolidayYear(ctx, int32(year))
	if err != nil || count == 0 {
		return err
	}
	start := pgtype.Date{Time: time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC), Valid: true}
	if err := q.DeleteYearHolidays(ctx, start); err != nil {
		return err
	}
	for _, event := range events {
		if _, err := q.CreateEvent(ctx, event); err != nil {
			return err
		}
	}
	if err := q.InvalidateSnapshotFrom(ctx, start); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type state struct {
	Code string `json:"Abkuerzung"`
}

type holiday struct {
	Date    string `json:"Datum"`
	Details struct {
		Name   string  `json:"Name"`
		States []state `json:"Laender"`
	} `json:"Feiertag"`
}

func fetch(ctx context.Context, url string, year int) ([]db.CreateEventParams, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+strconv.Itoa(year), nil)
	if err != nil {
		return nil, err
	}
	client := http.Client{Timeout: 4 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("holiday provider returned %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var holidays []holiday
	if err := json.Unmarshal(data, &holidays); err != nil {
		return nil, err
	}
	if holidays == nil {
		return nil, fmt.Errorf("missing holiday list")
	}
	var events []db.CreateEventParams
	for _, h := range holidays {
		date, err := time.Parse(time.DateOnly, h.Date)
		if err != nil || date.Year() != year || strings.TrimSpace(h.Details.Name) == "" {
			return nil, fmt.Errorf("invalid holiday for %d", year)
		}
		states := h.Details.States
		// Spiketime lists all 16 states for nationwide holidays.
		if len(states) != 16 && !slices.Contains(states, state{Code: "RP"}) {
			continue
		}
		day := pgtype.Date{Time: date, Valid: true}
		events = append(events, db.CreateEventParams{
			Title:     pgtype.Text{String: h.Details.Name, Valid: true},
			Type:      pgtype.Text{String: "HOLIDAY", Valid: true},
			Status:    pgtype.Text{String: "APPROVED", Valid: true},
			StartDate: day,
			EndDate:   day,
			AllDay:    true,
		})
	}
	return events, nil
}
