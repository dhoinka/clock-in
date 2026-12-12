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
)

const provider = "https://www.spiketime.de/feiertagapi/feiertage/"

func RunDaily(ctx context.Context, queries *db.Queries) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(nextImport(time.Now()))):
			Import(ctx, queries)
		}
	}
}

func nextImport(now time.Time) time.Time {
	next := time.Date(now.Year(), now.Month(), now.Day(), 3, 0, 0, 0, now.Location())
	if !next.After(now) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

func Import(ctx context.Context, queries *db.Queries) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	current := time.Now().Year()
	first := current
	day, err := queries.FirstWorkdayDate(ctx)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		slog.Warn("Could not check worklog history", "error", err)
	} else if day.Valid {
		first = min(current, day.Time.Year())
	}
	for year := current + 1; year >= first && ctx.Err() == nil; year-- {
		if err := importYear(ctx, queries, provider, year); err != nil {
			slog.Warn("Holiday import failed, will retry on the next import", "year", year, "error", err)
		}
	}
}

func importYear(ctx context.Context, queries *db.Queries, url string, year int) error {
	loaded, err := queries.HolidayYearLoaded(ctx, int32(year))
	if err != nil || loaded {
		return err
	}
	events, err := fetch(ctx, url, year)
	if err != nil {
		return err
	}
	return queries.ImportHolidays(ctx, *events)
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

func fetch(ctx context.Context, url string, year int) (*db.ImportHolidaysParams, error) {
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
	events := &db.ImportHolidaysParams{SyncYear: int32(year)}
	for _, h := range holidays {
		date, err := time.Parse(time.DateOnly, strings.TrimSuffix(h.Date, "T00:00:00"))
		if err != nil || date.Year() != year || strings.TrimSpace(h.Details.Name) == "" {
			return nil, fmt.Errorf("invalid holiday for %d", year)
		}
		states := h.Details.States
		// Spiketime lists all 16 states for nationwide holidays.
		if len(states) != 16 && !slices.Contains(states, state{Code: "RP"}) {
			continue
		}
		events.Names = append(events.Names, h.Details.Name)
		events.Dates = append(events.Dates, pgtype.Date{Time: date, Valid: true})
	}
	return events, nil
}
