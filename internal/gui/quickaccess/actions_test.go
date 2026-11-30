package quickaccess

import (
	"context"
	"testing"
)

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
