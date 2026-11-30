package annotate

import (
	"fmt"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// The annotation font lives in the model so text bounds (for hit testing and
// selection) match exactly what the renderer draws.

var (
	fontOnce sync.Once
	fontData *opentype.Font
	fontErr  error

	faceMu    sync.Mutex
	faceCache = map[float64]font.Face{}
)

func parsedFont() (*opentype.Font, error) {
	fontOnce.Do(func() {
		fontData, fontErr = opentype.Parse(gobold.TTF)
		if fontErr != nil {
			fontErr = fmt.Errorf("parse annotation font: %w", fontErr)
		}
	})
	return fontData, fontErr
}

// Face returns the annotation font face at size pixels. Faces are cached and
// shared, so callers must not use them concurrently with each other; the
// returned unlock function must be called when done.
func Face(size float64) (font.Face, func(), error) {
	f, err := parsedFont()
	if err != nil {
		return nil, nil, err
	}
	faceMu.Lock()
	face, ok := faceCache[size]
	if !ok {
		face, err = opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
		if err != nil {
			faceMu.Unlock()
			return nil, nil, fmt.Errorf("create font face: %w", err)
		}
		faceCache[size] = face
	}
	return face, faceMu.Unlock, nil
}

// TextLayout describes how a text annotation is laid out.
type TextLayout struct {
	Lines      []string
	Width      float64 // widest line
	LineHeight float64
	Ascent     float64
	Padding    float64 // space between text and its background box
}

// Height is the total text height.
func (l TextLayout) Height() float64 { return l.LineHeight * float64(len(l.Lines)) }

// LayoutText measures text at the given font size.
func LayoutText(text string, size float64) (TextLayout, error) {
	face, unlock, err := Face(size)
	if err != nil {
		return TextLayout{}, err
	}
	defer unlock()
	m := face.Metrics()
	l := TextLayout{
		Lines:      strings.Split(text, "\n"),
		LineHeight: fixedToFloat(m.Height),
		Ascent:     fixedToFloat(m.Ascent),
		Padding:    size * 0.3,
	}
	for _, line := range l.Lines {
		w := fixedToFloat(font.MeasureString(face, line))
		l.Width = max(l.Width, w)
	}
	return l, nil
}

func fixedToFloat(v fixed.Int26_6) float64 { return float64(v) / 64 }

// FontTTF is the annotation font file, so a toolkit that shows text being
// typed can use the same glyphs and metrics as the renderer.
func FontTTF() []byte { return gobold.TTF }
