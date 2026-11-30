package quickaccess

import (
	"context"
	"slices"
	"testing"
	"time"
)

func TestPrimaryAction(t *testing.T) {
	for _, tc := range []struct {
		copied, saved bool
		want          mainAction
	}{
		{false, false, mainCopy},
		{false, true, mainCopy},
		{true, false, mainSave},
		{true, true, mainNone},
	} {
		if got := primaryAction(tc.copied, tc.saved); got != tc.want {
			t.Errorf("primaryAction(copied=%v, saved=%v) = %v, want %v", tc.copied, tc.saved, got, tc.want)
		}
	}
}

func TestChipTexts(t *testing.T) {
	if got := chipTexts(nil, false, false); len(got) != 0 {
		t.Errorf("fresh capture: %q", got)
	}
	if got, want := chipTexts(nil, true, true), []string{"✓ Copied", "✓ Saved"}; !slices.Equal(got, want) {
		t.Errorf("copied and saved: %q, want %q", got, want)
	}
	v := &Video{Path: "/tmp/rec.gif", Duration: 72*time.Second + 400*time.Millisecond}
	if got, want := chipTexts(v, false, true), []string{"▶ 1:12 · GIF", "✓ Saved"}; !slices.Equal(got, want) {
		t.Errorf("recording: %q, want %q", got, want)
	}
}

func TestCanConvert(t *testing.T) {
	conv := Actions{ConvertGIF: func(_ context.Context) (Converted, error) { return Converted{}, nil }}
	for _, tc := range []struct {
		name string
		item Item
		a    Actions
		want bool
	}{
		{"mp4", Item{Video: &Video{Path: "a.mp4"}}, conv, true},
		{"already a gif", Item{Video: &Video{Path: "a.gif"}}, conv, false},
		{"image", Item{}, conv, false},
		{"no converter", Item{Video: &Video{Path: "a.mp4"}}, Actions{}, false},
	} {
		if got := canConvert(tc.item, tc.a); got != tc.want {
			t.Errorf("%s: canConvert = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestOffers(t *testing.T) {
	video := Item{Video: &Video{Path: "a.mp4"}}
	for _, tc := range []struct {
		name string
		item Item
		a    Actions
		o    Outcome
		want bool
	}{
		{"trim on recording", video, Actions{CanTrim: true}, Trim, true},
		{"trim on image", Item{}, Actions{CanTrim: true}, Trim, false},
		{"ocr without tesseract", Item{}, Actions{}, OCR, false},
		{"ocr on image", Item{}, Actions{CanOCR: true}, OCR, true},
		{"edit on recording", video, Actions{}, Edit, false},
		{"edit on image", Item{}, Actions{}, Edit, true},
	} {
		if got := offers(tc.item, tc.a, tc.o); got != tc.want {
			t.Errorf("%s: offers = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestFormatBytes(t *testing.T) {
	for n, want := range map[int64]string{512: "512 B", 184 << 10: "184 KB", 2516582: "2.4 MB"} {
		if got := formatBytes(n); got != want {
			t.Errorf("formatBytes(%d) = %q, want %q", n, got, want)
		}
	}
}
