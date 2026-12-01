package kit

import (
	"fmt"

	"github.com/Oppossome/recap-qt/internal/gui/ui"
)

func init() { ui.AddStyle(stylesheet) }

// stylesheet styles the kit widgets by object name. Colours come from the
// system palette; sizes from the design tokens.
func stylesheet(p ui.Palette) string {
	c := ui.CSS
	accentSoft := ui.WithAlpha(p.Accent, 0.18)
	return fmt.Sprintf(`
QFrame#kitGroup { background: %[1]s; border: 1px solid %[2]s; border-radius: 12px; }
QLabel#kitGroupTitle { color: %[3]s; font-size: 12px; font-weight: 600; padding: 0 4px; }
QLabel#kitPageTitle { font-size: 20px; font-weight: 700; }
QLabel#kitSubtitle, QLabel#kitNote { color: %[3]s; font-size: 12px; }
QLabel#kitError { color: %[4]s; font-size: 12px; }
QLabel#kitValue { color: %[3]s; background: %[5]s; border: 1px solid %[2]s; border-radius: 10px; padding: 2px 7px; font-size: 11px; }

QPushButton { color: %[6]s; background: %[7]s; border: 1px solid %[2]s; border-radius: 8px; min-height: 32px; padding: 0 16px; }
QPushButton:hover { background: %[8]s; }
QPushButton:disabled { color: %[3]s; }
QPushButton#kitPrimary { color: %[9]s; background: %[10]s; border: 1px solid transparent; }
QPushButton#kitPrimary:hover { background: %[11]s; }
QPushButton#kitPrimary:disabled { color: %[12]s; background: %[13]s; }

QFrame#kitSeg { background: %[5]s; border: 1px solid %[2]s; border-radius: 8px; }
QFrame#kitSeg QPushButton { color: %[3]s; background: transparent; border: 1px solid transparent; border-radius: 6px; min-height: 26px; padding: 0 12px; font-size: 12px; font-weight: 500; }
QFrame#kitSeg QPushButton:checked { color: %[6]s; background: %[7]s; border: 1px solid %[2]s; }

QPushButton#kitSwatch { border: 1px solid %[2]s; border-radius: 8px; min-height: 0; padding: 0; }
QPushButton#kitSwatch:checked { border: 2px solid %[10]s; }
QPushButton#kitDot { border: 1px solid %[2]s; border-radius: 11px; min-height: 0; padding: 0; }
QPushButton#kitDot:checked { border: 2px solid %[10]s; }

QLabel#kitKey { color: %[6]s; background: %[7]s; border: 1px solid %[14]s; border-bottom-width: 2px; border-radius: 6px; padding: 1px 6px; font-size: 11px; font-weight: 600; }
QLabel#kitHint { color: %[3]s; font-size: 12px; }
QLabel#kitBadge { color: %[6]s; background: %[15]s; border: 1px solid %[2]s; border-radius: 12px; padding: 5px 10px; font-size: 11px; }

QFrame#kitActionBar { border-top: 1px solid %[2]s; }
QFrame#kitMenu { background: %[17]s; border: 1px solid %[2]s; border-radius: 8px; }
QToolButton#kitClose { background: %[15]s; border: 1px solid %[2]s; border-radius: 12px; }
QToolButton#kitClose:hover { background: %[4]s; }
QPushButton#kitLink { color: %[10]s; background: transparent; border: none; min-height: 0; padding: 0 2px; font-size: 12px; }
QPushButton#kitLink:hover { text-decoration: underline; }
QLabel#kitStrong { color: %[6]s; font-size: 12px; font-weight: 600; }
QScrollArea#kitInspector { border: none; border-left: 1px solid %[2]s; }
QListWidget#kitSidebar { background: transparent; border: none; border-right: 1px solid %[2]s; padding: 12px 8px; outline: none; }
QListWidget#kitSidebar::item { color: %[3]s; border-radius: 8px; padding: 0 8px; }
QListWidget#kitSidebar::item:hover { color: %[6]s; background: %[1]s; }
QListWidget#kitSidebar::item:selected { color: %[6]s; background: %[16]s; }

QFrame#kitToolPill { background: %[1]s; border: 1px solid %[2]s; border-radius: 12px; }
QToolButton#kitTool { color: %[3]s; background: transparent; border: none; border-radius: 8px; min-width: 32px; min-height: 32px; }
QToolButton#kitTool:hover { background: %[7]s; }
QToolButton#kitTool:checked { background: %[16]s; }
QToolButton#kitTool:disabled { color: %[12]s; }
QToolButton#kitChip { color: %[6]s; background: transparent; border: none; border-radius: 8px; padding: 0 10px; }
QToolButton#kitChip:hover { background: %[7]s; }
QToolButton#kitChip:checked { background: %[16]s; }
QToolButton#kitChip:disabled { color: %[12]s; }
QToolButton#kitRecordStop:enabled { background: #ff3b30; }
QToolButton#kitRecordStop:enabled:hover { background: #ff5a50; }
QFrame#kitFlatPill { background: transparent; border: none; }
QPushButton#kitCountdown { background: transparent; border: none; border-radius: 12px; min-height: 0; }
QPushButton#kitCountdown:hover { background: %[7]s; }
QFrame#kitSep { background: %[14]s; }
QToolButton#kitClear { color: %[3]s; background: transparent; border: none; border-radius: 10px; }
QToolButton#kitClear:hover { background: %[7]s; }
QKeySequenceEdit QLineEdit { min-height: 28px; }
QToolButton#kitPlay { background: %[10]s; border: none; border-radius: 17px; }
QToolButton#kitPlay:hover { background: %[11]s; }
QPushButton#kitIO { min-height: 30px; padding: 0 10px; font-size: 12px; }
QLabel#kitMono, QPushButton#kitIO { font-family: "JetBrains Mono", "Noto Sans Mono", monospace; }
QLabel#kitReadout { color: %[3]s; font-size: 12px; }

QPushButton#kitMenuItem, QPushButton#kitMenuItemOn { background: transparent; border: none; border-radius: 5px; min-height: 30px; padding: 0; }
QPushButton#kitMenuItemOn { background: %[7]s; }
QLabel#kitMenuKeys { color: %[3]s; font-size: 11px; }
QLabel#kitMenuDanger { color: %[4]s; }
QToolButton#kitToolPrimary { background: %[10]s; border: none; border-radius: 8px; min-width: 32px; min-height: 32px; }
QToolButton#kitToolPrimary:hover { background: %[11]s; }
QFrame#kitSheet { background: %[17]s; border: 1px solid %[14]s; border-radius: 14px; }
QFrame#kitConfirm { background: %[18]s; border: 1px solid %[19]s; border-radius: 8px; }
QPushButton#kitDanger { color: #ffffff; background: %[4]s; border: 1px solid transparent; }
QLabel#kitDay { color: %[3]s; font-size: 12px; font-weight: 600; padding: 0 4px; }
QLabel#kitTitle { font-size: 15px; font-weight: 600; }
`,
		c(p.Surface()), c(p.Border), c(p.Muted()), c(p.Danger), c(p.Base), // 1–5
		c(p.Fg), c(p.SurfaceHover()), c(ui.Mix(p.SurfaceHover(), p.Fg, 0.08)), // 6–8
		c(p.AccentFg), c(p.Accent), c(ui.Mix(p.Accent, p.AccentFg, 0.12)), // 9–11
		c(ui.WithAlpha(p.AccentFg, 0.6)), c(ui.WithAlpha(p.Accent, 0.45)), // 12–13
		c(ui.WithAlpha(p.Fg, 0.18)), c(ui.WithAlpha(p.Bg, 0.85)), c(accentSoft), // 14–16
		c(p.Bg),                                                                 // 17
		c(ui.Mix(p.Surface(), p.Danger, 0.12)), c(ui.WithAlpha(p.Danger, 0.35)), // 18–19
	)
}
