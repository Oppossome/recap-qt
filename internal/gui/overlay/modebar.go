package overlay

import (
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/Oppossome/goshot/internal/gui/ui"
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
	label  string
	icon   []byte
	keyval uint // shortcut on the main row
	keypad uint // the same digit on the keypad
}{
	ModeScreenshot: {"Screenshot", icons.ImagePhotoCamera, gdk.KEY_1, gdk.KEY_KP_1},
	ModeText:       {"Text", icons.EditorTextFields, gdk.KEY_2, gdk.KEY_KP_2},
	ModeRecord:     {"Record", icons.AVVideocam, gdk.KEY_3, gdk.KEY_KP_3},
}

// Audio toggle shortcuts (Record mode only).
const (
	keySystemAudio = gdk.KEY_a
	keyMic         = gdk.KEY_m
)

// modeBar is the floating bar at the top of the capture screen that picks
// the mode and, for recordings, the audio sources.
type modeBar struct {
	mode            Mode
	audio           AudioChoice
	systemAvailable bool

	// GTK widgets, nil until build is called.
	box         *gtk.Box
	modes       [modeCount]*gtk.ToggleButton
	audioSep    *gtk.Separator
	system, mic *gtk.ToggleButton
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
		if k.Val == info.keyval || k.Val == info.keypad {
			b.setMode(Mode(i))
			return
		}
	}
	if b.mode != ModeRecord {
		return
	}
	switch k.Val {
	case keySystemAudio:
		b.toggleSystem()
	case keyMic:
		b.toggleMic()
	}
}

// build creates the bar's widgets: centred at the top of the screen, with
// a chip per mode and, in Record mode, the audio toggles. onChange runs
// after a click changed the bar.
func (b *modeBar) build(onChange func()) *gtk.Box {
	b.onChange = onChange
	b.box = ui.NewToolbar()
	b.box.SetHAlign(gtk.AlignCenter)
	b.box.SetVAlign(gtk.AlignStart)
	b.box.SetMarginTop(16)
	b.box.SetCursor(ui.Cursor("default"))
	// The bar swallows clicks so they never start a selection.
	b.box.AddController(gtk.NewGestureClick())

	for i, info := range modeInfo {
		btn := chip(info.icon, info.label)
		if i > 0 {
			btn.SetGroup(b.modes[0]) // GTK keeps exactly one mode active
		}
		btn.ConnectToggled(func() {
			if btn.Active() && b.mode != Mode(i) {
				b.setMode(Mode(i))
				b.changed()
			}
		})
		b.modes[i] = btn
		b.box.Append(btn)
	}
	b.audioSep = ui.NewSeparator()
	b.box.Append(b.audioSep)
	// The toggles set the choice from their state, so sync setting them is
	// a no-op.
	b.system = chip(icons.AVVolumeUp, "System audio")
	b.system.ConnectToggled(func() {
		if on := b.system.Active() && b.systemAvailable; on != b.audio.System {
			b.audio.System = on
			b.changed()
		}
	})
	b.mic = chip(icons.AVMic, "Mic")
	b.mic.ConnectToggled(func() {
		if on := b.mic.Active(); on != b.audio.Mic {
			b.audio.Mic = on
			b.changed()
		}
	})
	b.box.Append(b.system)
	b.box.Append(b.mic)
	b.sync()
	return b.box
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
	b.modes[b.mode].SetActive(true)
	record := b.mode == ModeRecord
	b.audioSep.SetVisible(record)
	b.system.SetVisible(record)
	b.mic.SetVisible(record)
	b.system.SetSensitive(b.systemAvailable)
	b.system.SetActive(b.audio.System)
	b.mic.SetActive(b.audio.Mic)
}

// chip is an icon-and-label toggle for a mode or an audio source.
func chip(icon []byte, label string) *gtk.ToggleButton {
	row := gtk.NewBox(gtk.OrientationHorizontal, 6)
	row.Append(ui.NewIcon(icon, 18, ui.Colors().Fg))
	row.Append(gtk.NewLabel(label))
	btn := gtk.NewToggleButton()
	btn.SetChild(row)
	btn.SetFocusOnClick(false)
	btn.SetCursor(ui.Cursor("pointer"))
	return btn
}
