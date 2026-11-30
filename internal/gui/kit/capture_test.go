package kit

import (
	"slices"
	"testing"
	"time"
)

func TestPrimaryAction(t *testing.T) {
	for _, tc := range []struct {
		copied, saved bool
		want          MainAction
	}{
		{false, false, MainCopy},
		{false, true, MainCopy},
		{true, false, MainSave},
		{true, true, MainNone},
	} {
		if got := PrimaryAction(tc.copied, tc.saved); got != tc.want {
			t.Errorf("PrimaryAction(copied=%v, saved=%v) = %v, want %v", tc.copied, tc.saved, got, tc.want)
		}
	}
}

func TestCaptureChips(t *testing.T) {
	if got := CaptureChips(false, 0, "/h/a.png", false, false); len(got) != 0 {
		t.Errorf("fresh capture: %q", got)
	}
	if got, want := CaptureChips(false, 0, "/h/a.png", true, true), []string{"✓ Copied", "✓ Saved"}; !slices.Equal(got, want) {
		t.Errorf("copied and saved: %q, want %q", got, want)
	}
	got := CaptureChips(true, 72*time.Second+400*time.Millisecond, "/tmp/rec.gif", false, true)
	if want := []string{"▶ 1:12 · GIF", "✓ Saved"}; !slices.Equal(got, want) {
		t.Errorf("recording: %q, want %q", got, want)
	}
}
