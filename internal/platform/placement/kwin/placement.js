// goshot placement script for KWin (Plasma 6).
// Wayland clients cannot position their own windows, so goshot loads this
// script while it runs. It places, above other windows:
//   - "goshot quick access <slot>" popups at the bottom-left of the active
//     screen, stacked upward by slot;
//   - the "goshot recording" bar at the top centre of the active screen;
//   - "goshot recording <bar|frame N> at <x>,<y>" windows (the bar beside
//     the recorded area and the frame around it) at x,y;
//   - "goshot pin <slot> [at <x>,<y>] opacity <percent>" pins at x,y (where
//     the capture was taken; without a position KWin places it). A pin is
//     placed once, so the user can move it; later title changes only
//     update its opacity.

const POPUP_PREFIX = "goshot quick access";
const RECORDING_TITLE = "goshot recording";
const RECORDING_PART_PATTERN = /^goshot recording (bar|frame [0-3]) at (-?\d+),(-?\d+)$/;
const PIN_PATTERN = /^goshot pin (\d+)(?: at (-?\d+),(-?\d+))? opacity (\d+)$/;
const MARGIN = 16;
const GAP = 12;

// Pins already placed, by window id.
const placedPins = {};

function caption(win) {
    return win && typeof win.caption === "string" ? win.caption : "";
}

function pin(win) {
    // Gio asks for no decorations, but KWin may still add server-side ones.
    win.noBorder = true;
    win.keepAbove = true;
    win.skipTaskbar = true;
    win.skipPager = true;
    win.skipSwitcher = true;
}

function placePin(win, match) {
    pin(win);
    const opacity = Math.max(10, Math.min(100, parseInt(match[4], 10)));
    win.opacity = opacity / 100;
    const id = String(win.internalId);
    if (placedPins[id] || match[2] === undefined) {
        return;
    }
    placedPins[id] = true;
    const g = win.clientGeometry;
    win.frameGeometry = {
        x: parseInt(match[2], 10),
        y: parseInt(match[3], 10),
        width: g.width,
        height: g.height,
    };
}

function place(win) {
    const title = caption(win);
    const pinMatch = PIN_PATTERN.exec(title);
    if (pinMatch) {
        placePin(win, pinMatch);
        return;
    }
    const partMatch = RECORDING_PART_PATTERN.exec(title);
    if (partMatch) {
        pin(win);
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
    pin(win);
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

workspace.windowRemoved.connect(function (win) {
    delete placedPins[String(win.internalId)];
});
