package overlay

import (
	"image"

	qt "github.com/mappu/miqt/qt6"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/Oppossome/recap-qt/internal/gui/kit"
	"github.com/Oppossome/recap-qt/internal/gui/ui"
)

// Mode is what the capture screen does with the selected area.
type Mode int

// Capture modes.
const (
	// ModeScreenshot annotates the selection in place, then saves/copies it.
	ModeScreenshot Mode = iota
	// ModeText recognises the selection's text.
	ModeText
	// ModeRecord records the selection.
	ModeRecord
	modeCount
)

// AudioChoice selects the sound sources a recording includes.
type AudioChoice struct {
	System bool // what the computer plays
	Mic    bool // the default microphone
}

var modeInfo = [modeCount]struct {
	label string
	icon  []byte
	key   qt.Key // shortcut, on the main row or the keypad
}{
	ModeScreenshot: {"Screenshot", icons.ImagePhotoCamera, qt.Key_1},
	ModeText:       {"Text", icons.EditorTextFields, qt.Key_2},
	ModeRecord:     {"Record", icons.AVVideocam, qt.Key_3},
}

// Audio toggle shortcuts (Record mode only).
const (
	keySystemAudio = qt.Key_A
	keyMic         = qt.Key_M
)

// modeBarTop is the bar's distance from the top of the screen.
const modeBarTop = 16

// modeBar is the floating bar at the top of the capture screen that picks
// the mode and, for recordings, the audio sources.
type modeBar struct {
	mode            Mode
	audio           AudioChoice
	systemAvailable bool

	// Qt widgets, nil until build is called.
	box         *kit.ToolPill
	modes       [modeCount]*qt.QToolButton
	audioSep    *qt.QWidget
	system, mic *qt.QToolButton
	onChange    func()
}

func newModeBar(in Input) modeBar {
	b := modeBar{audio: in.Audio, systemAvailable: in.SystemAudioAvailable}
	b.setMode(in.Mode)
	b.audio.System = b.audio.System && b.systemAvailable
	return b
}

func (b *modeBar) setMode(m Mode) {
	if m >= 0 && m < modeCount {
		b.mode = m
	}
}

func (b *modeBar) toggleSystem() {
	if b.systemAvailable {
		b.audio.System = !b.audio.System
	}
}

func (b *modeBar) toggleMic() { b.audio.Mic = !b.audio.Mic }

// handleKey applies a shortcut: 1–3 pick the mode; in Record mode A and M
// toggle system audio and the microphone.
func (b *modeBar) handleKey(k ui.Key) {
	if k.Mods != 0 {
		return
	}
	for i, info := range modeInfo {
		if k.Code == info.key {
			b.setMode(Mode(i))
			return
		}
	}
	if b.mode != ModeRecord {
		return
	}
	switch k.Code {
	case keySystemAudio:
		b.toggleSystem()
	case keyMic:
		b.toggleMic()
	}
}

// build creates the bar's widgets inside parent: a chip per mode and, in
// Record mode, the audio toggles. onChange runs after a click changed the
// bar.
func (b *modeBar) build(parent *qt.QWidget, onChange func()) *qt.QWidget {
	b.onChange = onChange
	b.box = kit.NewToolPill()
	b.box.SetParent(parent)
	ui.SetCursor(b.box.QWidget, qt.ArrowCursor)
	// The bar swallows clicks so they never start a selection.
	b.box.OnMousePressEvent(func(_ func(*qt.QMouseEvent), _ *qt.QMouseEvent) {})

	for i, info := range modeInfo {
		btn := b.chip(info.icon, info.label, true)
		btn.OnClicked(func() {
			if b.mode != Mode(i) {
				b.setMode(Mode(i))
				b.changed()
			}
		})
		b.modes[i] = btn
	}
	b.audioSep = b.box.AddSeparator()
	b.system = b.chip(icons.AVVolumeUp, "System audio", false)
	b.system.SetCheckable(true)
	b.system.OnClicked(func() {
		b.toggleSystem()
		b.changed()
	})
	b.mic = b.chip(icons.AVMic, "Mic", false)
	b.mic.SetCheckable(true)
	b.mic.OnClicked(func() {
		b.toggleMic()
		b.changed()
	})
	b.sync()
	return b.box.QWidget
}

// chip is an icon-and-label button for a mode or an audio source.
func (b *modeBar) chip(icon []byte, label string, exclusive bool) *qt.QToolButton {
	btn := b.box.AddTool(icon, label, exclusive)
	btn.SetText(label)
	btn.SetToolButtonStyle(qt.ToolButtonTextBesideIcon)
	btn.SetFixedSize2(0, 32)
	btn.SetMinimumWidth(0)
	btn.SetMaximumWidth(1 << 16)
	btn.SetSizePolicy2(qt.QSizePolicy__Preferred, qt.QSizePolicy__Fixed)
	kit.Name(btn.QObject, "kitChip")
	return btn
}

func (b *modeBar) changed() {
	b.sync()
	if b.onChange != nil {
		b.onChange()
	}
}

// sync shows the bar's state on its widgets.
func (b *modeBar) sync() {
	if b.box == nil {
		return
	}
	b.modes[b.mode].SetChecked(true)
	record := b.mode == ModeRecord
	b.audioSep.SetVisible(record)
	b.system.SetVisible(record)
	b.mic.SetVisible(record)
	b.system.SetEnabled(b.systemAvailable)
	b.system.SetChecked(b.audio.System)
	b.mic.SetChecked(b.audio.Mic)
	b.box.AdjustSize()
}

// place centres the bar at the top of a window of size win.
func (b *modeBar) place(win image.Point) {
	if b.box == nil {
		return
	}
	b.box.AdjustSize()
	b.box.Move((win.X-b.box.Width())/2, modeBarTop)
	b.box.Raise()
}
