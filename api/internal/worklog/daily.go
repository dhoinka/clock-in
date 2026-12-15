package worklog

import (
	"slices"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/dhoinka/clock-in/api-go/internal/duration"
)

// calculateDay returns gross time and the change to the running balance.
func calculateDay(date, now time.Time, entries []db.TimeEntry, firstDay bool, s schedule) (time.Duration, time.Duration, error) {
	gross := calculateGross(entries, now, s.breakTime)
	isWorkday := s.isWorkday(date)
	var delta time.Duration
	switch {
	case len(entries) > 0 && !slices.ContainsFunc(entries, isOpen):
		delta += gross
		if isWorkday && (firstDay || gross >= 0) {
			delta -= s.workingHours
		}
	case isWorkday && !date.Equal(dateOf(now)):
		delta -= s.workingHours
	}
	for _, entry := range entries {
		if entry.Type != correction {
			continue
		}
		if !entry.Duration.Valid {
			return 0, 0, invalidCorrection("Correction entries require a duration")
		}
		adjustment, ok := duration.Parse(entry.Duration.String)
		if !ok {
			return 0, 0, invalidCorrection("Invalid correction duration: " + entry.Duration.String)
		}
		delta += adjustment
	}
	return gross, delta, nil
}

func calculateGross(entries []db.TimeEntry, now time.Time, breakTime time.Duration) time.Duration {
	var gross time.Duration
	firstStandard := true
	startOfDay := dateOf(now)
	for _, entry := range entries {
		if entry.Type != standard {
			continue
		}
		var worked time.Duration
		switch {
		case entry.StartTs.Valid && entry.EndTs.Valid:
			worked = entry.EndTs.Time.Sub(entry.StartTs.Time)
		case entry.StartTs.Valid && entry.StartTs.Time.After(startOfDay):
			worked = now.Sub(entry.StartTs.Time)
		}
		gross += worked
		if firstStandard && worked > 6*time.Hour {
			gross -= breakTime
		}
		firstStandard = false
	}
	return gross
}
