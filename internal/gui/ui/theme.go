package ui

import (
	"fmt"
	"image/color"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// CSS returns the application stylesheet built from the shared colours.
func CSS() string {
	return fmt.Sprintf(`
window.goshot, window.goshot popover contents {
	background-color: %[1]s;
	color: %[2]s;
	font-size: 14px;
}
window.goshot .muted { color: %[3]s; }
window.goshot .heading { font-weight: bold; }
window.goshot .toast {
	background-color: %[4]s;
	color: %[2]s;
	border-radius: 8px;
	padding: 6px 12px;
}
.goshot-toolbar {
	background-color: %[5]s;
	border: 1px solid %[6]s;
	border-radius: %[7]dpx;
	padding: %[8]dpx;
}
.goshot-toolbar button.icon {
	min-width: %[9]dpx;
	min-height: %[9]dpx;
	padding: 0;
	margin-right: %[10]dpx;
	border-radius: %[11]dpx;
	border: none;
	box-shadow: none;
	background: none;
	color: %[2]s;
}
.goshot-toolbar button.icon:hover { background-color: %[12]s; }
.goshot-toolbar button.icon:active { background-color: %[13]s; }
.goshot-toolbar button.icon:checked,
.goshot-toolbar button.icon.active { background-color: %[14]s; }
.goshot-toolbar button.icon:disabled { opacity: 0.25; }
.goshot-toolbar separator {
	min-width: 1px;
	min-height: %[15]dpx;
	margin: 0 %[16]dpx;
	background-color: %[17]s;
}
button.chip {
	border-radius: 999px;
	padding: 2px 10px;
	min-height: 0;
}
button.chip:checked { background-color: %[14]s; color: %[2]s; }
button.suggested-action { background-color: %[14]s; color: %[2]s; }
window.goshot .error { color: #ff6b60; }
window.goshot entry.error { outline: 1px solid #ff6b60; }
window.goshot .accent { color: #8fb8ff; }
window.goshot .caption { font-size: 12px; }
window.goshot .chip {
	background-color: rgba(0,0,0,0.75);
	color: %[2]s;
	border-radius: 4px;
	padding: 3px 6px;
	font-size: 11px;
}
window.goshot .chip.pill { border-radius: 999px; padding: 4px 10px; font-size: 12px; }
.qa-pill {
	background-color: %[1]s;
	border: 1px solid %[6]s;
	border-radius: 999px;
	padding: 3px;
}
.qa-pill button { min-width: 0; min-height: 0; padding: 0; }
.qa-pill button:hover, .qa-pill button:checked { background-color: %[4]s; }
.qa-pill button.close:hover { background-color: rgba(229,72,77,0.88); }
.qa-menu {
	background-color: %[1]s;
	border: 1px solid %[6]s;
	border-radius: 8px;
	padding: 4px;
	box-shadow: 0 2px 6px rgba(0,0,0,0.35);
}
.qa-menu button { padding: 0 10px; border-radius: 5px; min-height: 0; }
.goshot-toolbar.flat-panel { border-radius: 0; }
.goshot-toolbar button.icon.record-stop.active { background-color: #ff3b30; }
button.countdown { border-radius: 0; background-color: %[5]s; }
`,
		CSSColor(Panel), CSSColor(Text), CSSColor(TextMuted), CSSColor(PanelLight),
		CSSColor(ToolbarBg), CSSColor(ToolbarBorder), ToolbarRadiusDp, ToolbarPadDp,
		ButtonDp, buttonGapDp, ButtonRadiusDp, CSSColor(ButtonHover), CSSColor(ButtonActive),
		CSSColor(Accent), separatorDp, separatorGapDp, CSSColor(SeparatorFg))
}

// CSSColor formats c as a CSS rgba() value.
func CSSColor(c color.NRGBA) string {
	return fmt.Sprintf("rgba(%d,%d,%d,%.3f)", c.R, c.G, c.B, float64(c.A)/255)
}

// installTheme prefers GTK's dark variant and installs goshot's stylesheet.
// It must be called on the main thread after gtk.Init.
func installTheme() {
	preferDark()
	display := gdk.DisplayGetDefault()
	if display == nil {
		return
	}
	provider := gtk.NewCSSProvider()
	provider.LoadFromString(CSS())
	gtk.StyleContextAddProviderForDisplay(display, provider, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
}
