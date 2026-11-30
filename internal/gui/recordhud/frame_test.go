package recordhud

import (
	"image"
	"math"
	"testing"
)

func TestArrange(t *testing.T) {
	screen := image.Rect(0, 0, 1920, 1080)
	bar := image.Pt(360, 52)

	t.Run("frame around the area and bar below", func(t *testing.T) {
		area := image.Rect(400, 200, 1400, 800)
		a := arrange(area, screen, bar)
		want := []image.Rectangle{
			image.Rect(397, 197, 1403, 200),
			image.Rect(397, 800, 1403, 803),
			image.Rect(397, 200, 400, 800),
			image.Rect(1400, 200, 1403, 800),
		}
		if len(a.frame) != len(want) {
			t.Fatalf("frame = %v, want %v", a.frame, want)
		}
		for i := range want {
			if a.frame[i] != want[i] {
				t.Errorf("edge %d = %v, want %v", i, a.frame[i], want[i])
			}
		}
		if !a.barBeside || a.bar != image.Pt(720, 811) {
			t.Errorf("bar = %v (beside %v), want (720,811)", a.bar, a.barBeside)
		}
	})

	t.Run("bar above when there is no room below", func(t *testing.T) {
		a := arrange(image.Rect(400, 200, 1400, 1060), screen, bar)
		if !a.barBeside || a.bar != image.Pt(720, 137) {
			t.Errorf("bar = %v (beside %v), want (720,137)", a.bar, a.barBeside)
		}
	})

	t.Run("bar clamped to the screen", func(t *testing.T) {
		a := arrange(image.Rect(0, 100, 100, 200), screen, bar)
		if a.bar.X != 0 {
			t.Errorf("bar x = %d, want 0", a.bar.X)
		}
	})

	t.Run("full screen: nothing outside the area", func(t *testing.T) {
		a := arrange(screen, screen, bar)
		if len(a.frame) != 0 || a.barBeside {
			t.Errorf("arrange(full screen) = %+v, want no frame and default bar", a)
		}
	})

	t.Run("edges never cover the area", func(t *testing.T) {
		area := image.Rect(0, 1, 1920, 900) // touches the left and right edges
		a := arrange(area, screen, bar)
		if len(a.frame) != 2 {
			t.Fatalf("frame = %v, want only top and bottom edges", a.frame)
		}
		for _, e := range a.frame {
			if e.Overlaps(area) || !e.In(screen) {
				t.Errorf("edge %v overlaps the area or leaves the screen", e)
			}
		}
	})
}

func TestToDp(t *testing.T) {
	// 1.5x: pixel 100 is at 66.67dp, so the area grows outward to cover it.
	got := toDp(image.Rect(100, 100, 301, 301), 1.5)
	if want := image.Rect(66, 66, 201, 201); got != want {
		t.Errorf("toDp = %v, want %v", got, want)
	}
	if got := toPx(image.Pt(66, -10), 1.5); got != image.Pt(99, -15) {
		t.Errorf("toPx = %v, want (99,-15)", got)
	}
}

func TestArrangeFractionalScaleStaysOutsideArea(t *testing.T) {
	// A 2880x1920 panel at 1.7x (1695x1130 compositor units).
	const unit = 1.7
	area := image.Rect(341, 217, 1903, 1101)
	a := arrange(toDp(area, unit), toDp(image.Rect(0, 0, 2880, 1920), unit), image.Pt(barWidthDp, barHeightDp))
	if len(a.frame) != 4 || !a.barBeside {
		t.Fatalf("arrange = %+v, want four edges and the bar beside the area", a)
	}
	px := func(r image.Rectangle) image.Rectangle {
		return image.Rectangle{Min: toPx(r.Min, unit), Max: toPx(r.Max, unit)}
	}
	for _, e := range a.frame {
		if px(e).Overlaps(area) {
			t.Errorf("edge %v (%v px) overlaps the recorded area %v", e, px(e), area)
		}
	}
	if bar := px(image.Rectangle{Min: a.bar, Max: a.bar.Add(image.Pt(barWidthDp, barHeightDp))}); bar.Overlaps(area) {
		t.Errorf("bar %v px overlaps the recorded area %v", bar, area)
	}
}

// Windows placed at exact coordinates must ignore panels' reserved space,
// or a top panel pushes the frame down off the recorded area.
func TestPinnedLayerIgnoresPanels(t *testing.T) {
	if pinnedLayer.ExclusiveZone != -1 {
		t.Errorf("ExclusiveZone = %d, want -1", pinnedLayer.ExclusiveZone)
	}
}

// The compositor snaps each surface to whole pixels, which can widen an
// edge past its exact bounds by up to a pixel on either side. Even then the frame must stay out
// of the recorded area, at every fractional scale and area offset.
func TestFrameSurvivesPixelSnapping(t *testing.T) {
	screen := image.Rect(0, 0, 2880, 1920)
	for _, unit := range []float32{1, 1.25, 1.5, 1.7, 1.75, 2} {
		for off := 300; off < 320; off++ {
			area := image.Rect(off, off, off+1000, off+600)
			a := arrange(frameArea(area, unit), toDp(screen, unit), image.Pt(barWidthDp, barHeightDp))
			for _, e := range a.frame {
				s := float64(unit)
				snapped := image.Rect(
					int(math.Floor(float64(e.Min.X)*s))-1, int(math.Floor(float64(e.Min.Y)*s))-1,
					int(math.Ceil(float64(e.Max.X)*s))+1, int(math.Ceil(float64(e.Max.Y)*s))+1,
				) // rounded outward, then grown a pixel each side
				if snapped.Overlaps(area) {
					t.Fatalf("scale %v, area %v: edge %v dp (%v px snapped) overlaps the area", unit, area, e, snapped)
				}
			}
		}
	}
}
