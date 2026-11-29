package ocr

import (
	"bufio"
	"fmt"
	"image"
	"io"
	"strconv"
	"strings"
)

// Result is recognised text, structured as tesseract reports it.
type Result struct {
	Blocks []Block
}

// Block is a region of text (a column or a text box).
type Block struct {
	Box        image.Rectangle
	Paragraphs []Paragraph
}

// Paragraph is a group of lines.
type Paragraph struct {
	Box   image.Rectangle
	Lines []Line
}

// Line is one line of words.
type Line struct {
	Box   image.Rectangle
	Words []Word
}

// Word is one recognised word with its box (in the source image's
// coordinates) and confidence (0–100).
type Word struct {
	Text       string
	Box        image.Rectangle
	Confidence float64
}

// Text joins words with spaces and lines with newlines, and separates
// paragraphs (and blocks) with a blank line.
func (r Result) Text() string {
	var paras []string
	for _, b := range r.Blocks {
		for _, p := range b.Paragraphs {
			var lines []string
			for _, l := range p.Lines {
				words := make([]string, 0, len(l.Words))
				for _, w := range l.Words {
					words = append(words, w.Text)
				}
				if s := strings.Join(words, " "); s != "" {
					lines = append(lines, s)
				}
			}
			if len(lines) > 0 {
				paras = append(paras, strings.Join(lines, "\n"))
			}
		}
	}
	return strings.Join(paras, "\n\n")
}

// TSV levels.
const (
	levelPage = iota + 1
	levelBlock
	levelParagraph
	levelLine
	levelWord
)

// tsvColumns is tesseract's TSV header.
var tsvColumns = []string{"level", "page_num", "block_num", "par_num", "line_num", "word_num", "left", "top", "width", "height", "conf", "text"}

// ParseTSV reads tesseract's TSV output. Structural rows (pages, blocks,
// paragraphs, lines) carry conf -1; word rows with blank text are skipped.
func ParseTSV(r io.Reader) (Result, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	if !sc.Scan() {
		if err := sc.Err(); err != nil {
			return Result{}, fmt.Errorf("read OCR output: %w", err)
		}
		return Result{}, nil // no output at all: no text
	}
	if header := strings.Split(strings.TrimRight(sc.Text(), "\r"), "\t"); !equalFold(header, tsvColumns) {
		return Result{}, fmt.Errorf("unexpected OCR output header %q", sc.Text())
	}
	var res Result
	for n := 2; sc.Scan(); n++ {
		line := strings.TrimRight(sc.Text(), "\r")
		if line == "" {
			continue
		}
		row, err := parseRow(line)
		if err != nil {
			return Result{}, fmt.Errorf("OCR output line %d: %w", n, err)
		}
		res.add(row)
	}
	if err := sc.Err(); err != nil {
		return Result{}, fmt.Errorf("read OCR output: %w", err)
	}
	return res, nil
}

func equalFold(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !strings.EqualFold(strings.TrimSpace(a[i]), b[i]) {
			return false
		}
	}
	return true
}

type row struct {
	level int
	box   image.Rectangle
	conf  float64
	text  string
}

func parseRow(line string) (row, error) {
	f := strings.SplitN(line, "\t", len(tsvColumns))
	if len(f) < len(tsvColumns)-1 {
		return row{}, fmt.Errorf("%d columns, want %d", len(f), len(tsvColumns))
	}
	ints := make([]int, 10)
	for i := range ints {
		v, err := strconv.Atoi(f[i])
		if err != nil {
			return row{}, fmt.Errorf("column %s: %w", tsvColumns[i], err)
		}
		ints[i] = v
	}
	conf, err := strconv.ParseFloat(f[10], 64)
	if err != nil {
		return row{}, fmt.Errorf("column conf: %w", err)
	}
	r := row{
		level: ints[0],
		box:   image.Rect(ints[6], ints[7], ints[6]+ints[8], ints[7]+ints[9]),
		conf:  conf,
	}
	if len(f) == len(tsvColumns) {
		r.text = strings.TrimSpace(f[11])
	}
	return r, nil
}

// add appends a row at its level, creating parents as needed so a word
// is never lost even if a structural row is missing.
func (res *Result) add(r row) {
	switch r.level {
	case levelPage:
	case levelBlock:
		res.Blocks = append(res.Blocks, Block{Box: r.box})
	case levelParagraph:
		b := res.lastBlock()
		b.Paragraphs = append(b.Paragraphs, Paragraph{Box: r.box})
	case levelLine:
		p := res.lastBlock().lastParagraph()
		p.Lines = append(p.Lines, Line{Box: r.box})
	case levelWord:
		if r.text == "" {
			return
		}
		l := res.lastBlock().lastParagraph().lastLine()
		l.Words = append(l.Words, Word{Text: r.text, Box: r.box, Confidence: r.conf})
	}
}

func (res *Result) lastBlock() *Block {
	if len(res.Blocks) == 0 {
		res.Blocks = append(res.Blocks, Block{})
	}
	return &res.Blocks[len(res.Blocks)-1]
}

func (b *Block) lastParagraph() *Paragraph {
	if len(b.Paragraphs) == 0 {
		b.Paragraphs = append(b.Paragraphs, Paragraph{})
	}
	return &b.Paragraphs[len(b.Paragraphs)-1]
}

func (p *Paragraph) lastLine() *Line {
	if len(p.Lines) == 0 {
		p.Lines = append(p.Lines, Line{})
	}
	return &p.Lines[len(p.Lines)-1]
}

// scaleBoxes maps boxes from the preprocessed image (scaled by scale and
// starting at 0,0) back to the source image.
func (res *Result) scaleBoxes(origin image.Point, scale int) {
	conv := func(r image.Rectangle) image.Rectangle {
		return image.Rect(r.Min.X/scale, r.Min.Y/scale, (r.Max.X+scale-1)/scale, (r.Max.Y+scale-1)/scale).Add(origin)
	}
	for bi := range res.Blocks {
		b := &res.Blocks[bi]
		b.Box = conv(b.Box)
		for pi := range b.Paragraphs {
			p := &b.Paragraphs[pi]
			p.Box = conv(p.Box)
			for li := range p.Lines {
				l := &p.Lines[li]
				l.Box = conv(l.Box)
				for wi := range l.Words {
					l.Words[wi].Box = conv(l.Words[wi].Box)
				}
			}
		}
	}
}
