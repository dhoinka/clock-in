// Package duration handles the worklog's user-facing duration format.
package duration

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var pattern = regexp.MustCompile(`^(-)?(?:(\d+)d)?[\s\v]*(?:(\d+)h)?[\s\v]*(?:(\d+)m)?[\s\v]*(?:(\d+)s)?[\s\v]*(?:(\d+)ms)?$`)

func Parse(input string) (time.Duration, bool) {
	matches := pattern.FindStringSubmatch(strings.TrimSpace(input))
	if matches == nil {
		return 0, false
	}

	var result time.Duration
	hasUnit := false
	units := [...]time.Duration{24 * time.Hour, time.Hour, time.Minute, time.Second, time.Millisecond}
	for i, unit := range units {
		part := matches[i+2]
		if part == "" {
			continue
		}
		hasUnit = true
		amount, err := strconv.ParseInt(part, 10, 64)
		if err != nil || amount > (math.MaxInt64-int64(result))/int64(unit) {
			return 0, false
		}
		result += time.Duration(amount) * unit
	}
	if matches[1] == "-" {
		result = -result
	}
	return result, hasUnit
}

func Format(value time.Duration) string {
	totalMinutes := value / time.Minute
	sign := ""
	if value < 0 {
		totalMinutes = -totalMinutes
		sign = "-"
	}

	hours, minutes := totalMinutes/60, totalMinutes%60
	switch {
	case hours > 0 && minutes > 0:
		return fmt.Sprintf("%s%dh %dm", sign, hours, minutes)
	case hours > 0:
		return fmt.Sprintf("%s%dh", sign, hours)
	case minutes > 0 || sign == "":
		return fmt.Sprintf("%s%dm", sign, minutes)
	default:
		return sign
	}
}
