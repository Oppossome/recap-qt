// goshot placement script for KWin (Plasma 6).
// Wayland clients cannot position their own windows, so goshot loads this
// script while it runs. It places windows whose caption starts with
// "goshot quick access <slot>" at the bottom-left of the active screen,
// stacked upward by slot, and keeps them above other windows.

const PREFIX = "goshot quick access";
const MARGIN = 16;
const GAP = 12;

function isPopup(win) {
    return win && typeof win.caption === "string" && win.caption.indexOf(PREFIX) === 0;
}

function place(win) {
    if (!isPopup(win)) {
        return;
    }
    // Gio asks for no decorations, but KWin may still add server-side ones.
    win.noBorder = true;
    const slot = parseInt(win.caption.slice(PREFIX.length).trim(), 10) || 0;
    const area = workspace.clientArea(KWin.PlacementArea, workspace.activeScreen, workspace.currentDesktop);
    // Use the client size: the frame may still include the removed title bar.
    const g = win.clientGeometry;
    const y = area.y + area.height - MARGIN - g.height - slot * (g.height + GAP);
    win.keepAbove = true;
    win.skipTaskbar = true;
    win.skipPager = true;
    win.skipSwitcher = true;
    win.frameGeometry = {
        x: area.x + MARGIN,
        y: Math.max(area.y, y),
        width: g.width,
        height: g.height,
    };
}

workspace.windowAdded.connect(function (win) {
    place(win);
    // The caption can arrive after the window is mapped.
    win.captionChanged.connect(function () { place(win); });
});
