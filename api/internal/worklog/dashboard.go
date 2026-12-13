package worklog

import (
	"context"
	"errors"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/dhoinka/clock-in/api-go/internal/duration"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type Dashboard struct {
	AsOf             string           `json:"asOf"`
	SessionStart     *string          `json:"sessionStart"`
	ExpectedCheckout *string          `json:"expectedCheckout"`
	Target           string           `json:"target"`
	RemainingWork    string           `json:"remainingWork"`
	Progress         int              `json:"progress"`
	PendingBreak     string           `json:"pendingBreak"`
	DeductedBreak    string           `json:"deductedBreak"`
	OvertimeBalance  string           `json:"overtimeBalance"`
	BalanceThrough   string           `json:"balanceThrough"`
	MissingCheckout  *MissingCheckout `json:"missingCheckout"`
}

type MissingCheckout struct {
	Date      string `json:"date"`
	Start     string `json:"start"`
	DateCount int64  `json:"dateCount"`
}

const localLayout = "2006-01-02T15:04:05"

func emptyStatus(ctx context.Context, q *db.Queries, now time.Time) (Status, error) {
	// Polling must not start a new ledger before the user's first booking.
	first, err := q.FirstWorkdayDate(ctx)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Status{}, err
	}
	if first.Valid && first.Time.Before(dateOf(now)) {
		return recalculateStatus(ctx, q, asDate(dateOf(now)), nil, now)
	}
	d, err := buildDashboard(ctx, q, nil, now, 0)
	return Status{Dashboard: d}, err
}

func buildDashboard(ctx context.Context, q *db.Queries, entries []db.TimeEntry, now time.Time, balance time.Duration) (Dashboard, error) {
	today := dateOf(now)
	s, err := loadSchedule(ctx, q, today, today)
	if err != nil {
		return Dashboard{}, err
	}
	d := forecast(entries, now, s)
	through := today
	if len(entries) == 0 || d.SessionStart != nil {
		through = today.AddDate(0, 0, -1)
		prior, err := q.GetWorkday(ctx, asDate(through))
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return Dashboard{}, err
		}
		balance = time.Duration(prior.Balance.Int64)
	}
	d.BalanceThrough = through.Format(time.DateOnly)
	d.OvertimeBalance = duration.Format(balance.Truncate(time.Minute))
	if balance >= time.Minute {
		d.OvertimeBalance = "+" + d.OvertimeBalance
	}
	missing, err := q.OldestMissingCheckout(ctx, asDate(today))
	if err == nil {
		d.MissingCheckout = &MissingCheckout{
			Date:      missing.Date.Time.Format(time.DateOnly),
			Start:     missing.Started.Time.Format(localLayout),
			DateCount: missing.DateCount,
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Dashboard{}, err
	}
	return d, nil
}

func forecast(entries []db.TimeEntry, now time.Time, s schedule) Dashboard {
	totals := measureWork(entries, now, s.breakTime)
	d := Dashboard{
		AsOf:          now.Format(localLayout),
		Target:        "0m",
		RemainingWork: "0m",
		PendingBreak:  "0m",
		DeductedBreak: duration.Format(totals.deducted),
	}
	open := lastOpenIndex(entries)
	if open >= 0 {
		d.SessionStart = formatTimestamp(entries[open].StartTs)
	}
	if !s.isWorkday(dateOf(now)) || s.workingHours <= 0 {
		return d
	}
	d.Target = duration.Format(s.workingHours)
	remaining := s.workingHours - totals.gross
	if remaining <= 0 {
		d.Progress = 100
		return d
	}
	d.Progress = min(99, max(0, int(100*float64(totals.gross)/float64(s.workingHours)+0.5)))
	d.RemainingWork = duration.Format((remaining + time.Minute - 1).Truncate(time.Minute))
	// Simulate continuing or resuming until the target. Only a newly
	// triggered deduction extends the finish time.
	if open < 0 {
		entries = append(entries, db.TimeEntry{Type: standard, StartTs: pgtype.Timestamp{Time: now, Valid: true}})
	}
	finish := now.Add(remaining)
	if !dateOf(finish).Equal(dateOf(now)) {
		return d
	}
	pending := measureWork(entries, finish, s.breakTime).deducted - totals.deducted
	d.PendingBreak = duration.Format(pending)
	finish = finish.Add(pending + time.Minute - 1).Truncate(time.Minute)
	if dateOf(finish).Equal(dateOf(now)) {
		value := finish.Format(localLayout)
		d.ExpectedCheckout = &value
	}
	return d
}
