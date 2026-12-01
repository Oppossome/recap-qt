// recap-qt placement script for KWin (Plasma 6).
// Wayland clients cannot position their own windows, so recap-qt loads this
// script while it runs. It places, above other windows:
//   - "recap-qt quick access <slot>" popups at the bottom-left of the active
//     screen, stacked upward by slot;
//   - the "recap-qt recording" bar at the top centre of the active screen;
//   - "recap-qt recording <bar|frame N> at <x>,<y>" windows (the bar beside
//     the recorded area and the frame around it) at x,y.

const POPUP_PREFIX = "recap-qt quick access";
const RECORDING_TITLE = "recap-qt recording";
const RECORDING_PART_PATTERN = /^recap-qt recording (bar|frame [0-3]) at (-?\d+),(-?\d+)$/;
const MARGIN = 16;
const GAP = 12;

function caption(win) {
    return win && typeof win.caption === "string" ? win.caption : "";
}

function keepOnTop(win) {
    // Gio asks for no decorations, but KWin may still add server-side ones.
    win.noBorder = true;
    win.keepAbove = true;
    win.skipTaskbar = true;
    win.skipPager = true;
    win.skipSwitcher = true;
}

function place(win) {
    const title = caption(win);
    const partMatch = RECORDING_PART_PATTERN.exec(title);
    if (partMatch) {
        keepOnTop(win);
        const g = win.clientGeometry;
        win.frameGeometry = {
            x: parseInt(partMatch[2], 10),
            y: parseInt(partMatch[3], 10),
            width: g.width,
            height: g.height,
        };
        return;
    }
    const isPopup = title.indexOf(POPUP_PREFIX) === 0;
    const isRecording = title === RECORDING_TITLE;
    if (!isPopup && !isRecording) {
        return;
    }
    keepOnTop(win);
    const area = workspace.clientArea(KWin.PlacementArea, workspace.activeScreen, workspace.currentDesktop);
    // Use the client size: the frame may still include the removed title bar.
    const g = win.clientGeometry;
    let x, y;
    if (isPopup) {
        const slot = parseInt(title.slice(POPUP_PREFIX.length).trim(), 10) || 0;
        x = area.x + MARGIN;
        y = Math.max(area.y, area.y + area.height - MARGIN - g.height - slot * (g.height + GAP));
    } else {
        x = area.x + Math.round((area.width - g.width) / 2);
        y = area.y + MARGIN;
    }
    win.frameGeometry = { x: x, y: y, width: g.width, height: g.height };
}

workspace.windowAdded.connect(function (win) {
    place(win);
    // The caption can arrive after the window is mapped.
    win.captionChanged.connect(function () { place(win); });
});
