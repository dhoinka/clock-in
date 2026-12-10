package duration

import (
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	tests := map[string]time.Duration{
		"  -1h 30m  ":      -90 * time.Minute,
		"1d 2h3m 4s 5ms":   26*time.Hour + 3*time.Minute + 4*time.Second + 5*time.Millisecond,
		"- 1h":             -time.Hour,
		"0ms":              0,
		"9223372036854ms":  9223372036854 * time.Millisecond,
		"-9223372036854ms": -9223372036854 * time.Millisecond,
	}
	for input, want := range tests {
		if got, valid := Parse(input); !valid || got != want {
			t.Errorf("Parse(%q) = %v, %v, want %v, true", input, got, valid, want)
		}
	}
	for _, input := range []string{"", "-", "---1h", "1m 2h", "- 1d", "1 h", "9223372036855ms", "1h9223372036854ms"} {
		if _, valid := Parse(input); valid {
			t.Errorf("Parse(%q) unexpectedly succeeded", input)
		}
	}
}

func TestFormat(t *testing.T) {
	tests := map[time.Duration]string{
		8 * time.Hour:                 "8h",
		30 * time.Minute:              "30m",
		8*time.Hour + 30*time.Minute:  "8h 30m",
		-8*time.Hour - 30*time.Minute: "-8h 30m",
		-time.Millisecond:             "-",
		0:                             "0m",
	}
	for input, want := range tests {
		if got := Format(input); got != want {
			t.Errorf("Format(%v) = %q, want %q", input, got, want)
		}
	}
}
