package ui

import (
	"testing"
	"time"
)

func TestFormatDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0:                       "0:00",
		1500 * time.Millisecond: "0:01",
		75 * time.Second:        "1:15",
		time.Hour + 2*time.Minute + 3*time.Second: "1:02:03",
	} {
		if got := FormatDuration(d); got != want {
			t.Errorf("FormatDuration(%v) = %q, want %q", d, got, want)
		}
	}
}
