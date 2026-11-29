package app

import (
	"strings"
	"testing"
)

func TestTextSummaryAndFirstLine(t *testing.T) {
	if got := textSummary("héllo\nworld"); got != "Copied 11 characters" {
		t.Errorf("summary = %q", got)
	}
	if got := textSummary("x"); got != "Copied 1 character" {
		t.Errorf("summary = %q", got)
	}
	if got := firstLine("first\nsecond"); got != "first" {
		t.Errorf("first line = %q", got)
	}
	long := strings.Repeat("ä", 100)
	if got := firstLine(long); got != strings.Repeat("ä", 80)+"…" {
		t.Errorf("long line = %q", got)
	}
}
