//! The windows a click can snap to (docs/03-windows §04 › Window snapping).
//!
//! `EnumWindows` already gives top-level windows topmost first. What is read about each one
//! is gathered in [`Candidate`]; which of them count is decided by [`snappable`], which is
//! plain Rust and tested here.

use recap_core::PxRect;
use windows_sys::Win32::Foundation::{HWND, LPARAM, RECT};
use windows_sys::Win32::Graphics::Dwm::{
    DWMWA_CLOAKED, DWMWA_EXTENDED_FRAME_BOUNDS, DwmGetWindowAttribute,
};
use windows_sys::Win32::UI::WindowsAndMessaging::{
    EnumWindows, GWL_EXSTYLE, GetClassNameW, GetWindowDisplayAffinity, GetWindowLongPtrW,
    GetWindowRect, GetWindowTextW, IsIconic, IsWindowVisible, WDA_EXCLUDEFROMCAPTURE,
    WS_EX_TOOLWINDOW, WS_EX_TRANSPARENT,
};
use windows_sys::core::BOOL;

use crate::WindowInfo;

/// What [`snappable`] needs to know about one top-level window.
#[derive(Debug, Clone, Default)]
struct Candidate {
    title: String,
    class: String,
    /// The visible frame (`DWMWA_EXTENDED_FRAME_BOUNDS`), in device pixels.
    rect: PxRect,
    visible: bool,
    minimised: bool,
    /// On another virtual desktop, or a suspended Store app (`DWMWA_CLOAKED`).
    cloaked: bool,
    /// `WS_EX_TOOLWINDOW`: tooltips, menus, floating palettes, Recap's own overlays.
    tool: bool,
    /// `WS_EX_TRANSPARENT`: clicks go through it, so it is nothing to aim at.
    click_through: bool,
    /// `WDA_EXCLUDEFROMCAPTURE`: not in the frozen image either.
    excluded: bool,
}

/// The desktop's own windows: the wallpaper and the taskbars.
const SHELL_CLASSES: &[&str] = &[
    "Progman",
    "WorkerW",
    "Shell_TrayWnd",
    "Shell_SecondaryTrayWnd",
];

/// Windows a click can snap to, from candidates listed topmost first.
fn snappable(candidates: Vec<Candidate>) -> Vec<WindowInfo> {
    candidates
        .into_iter()
        .filter(|c| c.visible && !c.minimised && !c.cloaked)
        .filter(|c| !c.tool && !c.click_through && !c.excluded)
        .filter(|c| !SHELL_CLASSES.contains(&c.class.as_str()))
        .filter(|c| c.rect.width > 0 && c.rect.height > 0)
        .map(|c| WindowInfo {
            title: c.title,
            rect: c.rect,
        })
        .collect()
}

/// The windows on the desktop now, topmost first, in device pixels.
pub fn windows() -> Vec<WindowInfo> {
    unsafe extern "system" fn add(window: HWND, out: LPARAM) -> BOOL {
        // SAFETY: `out` is the Vec passed below, alive for the whole enumeration.
        unsafe { (*(out as *mut Vec<HWND>)).push(window) };
        1
    }
    let mut found: Vec<HWND> = Vec::new();
    // SAFETY: the callback only writes to `found`, which outlives the call.
    unsafe { EnumWindows(Some(add), &mut found as *mut Vec<HWND> as LPARAM) };
    snappable(found.into_iter().map(candidate).collect())
}

/// Read what [`snappable`] needs. A window that closed meanwhile reads as invisible.
fn candidate(window: HWND) -> Candidate {
    // SAFETY: queries on a window handle; each output buffer is ours and sized as passed.
    // None of them sends the window a message, so a hung app cannot hold the freeze up.
    unsafe {
        let visible = IsWindowVisible(window) != 0;
        if !visible {
            return Candidate::default();
        }
        let ex = GetWindowLongPtrW(window, GWL_EXSTYLE) as u32;
        let mut cloaked = 0u32;
        DwmGetWindowAttribute(
            window,
            DWMWA_CLOAKED as u32,
            (&mut cloaked as *mut u32).cast(),
            size_of::<u32>() as u32,
        );
        let mut affinity = 0u32;
        GetWindowDisplayAffinity(window, &mut affinity);
        // The frame as drawn: GetWindowRect would include the invisible resize border.
        let mut r = RECT::default();
        if DwmGetWindowAttribute(
            window,
            DWMWA_EXTENDED_FRAME_BOUNDS as u32,
            (&mut r as *mut RECT).cast(),
            size_of::<RECT>() as u32,
        ) != 0
        {
            GetWindowRect(window, &mut r);
        }
        let text = |read: unsafe extern "system" fn(HWND, *mut u16, i32) -> i32| {
            let mut buf = [0u16; 256];
            let n = read(window, buf.as_mut_ptr(), buf.len() as i32).max(0) as usize;
            String::from_utf16_lossy(&buf[..n.min(buf.len())])
        };
        Candidate {
            title: text(GetWindowTextW),
            class: text(GetClassNameW),
            rect: super::to_rect(r),
            visible,
            minimised: IsIconic(window) != 0,
            cloaked: cloaked != 0,
            tool: ex & WS_EX_TOOLWINDOW != 0,
            click_through: ex & WS_EX_TRANSPARENT != 0,
            excluded: affinity == WDA_EXCLUDEFROMCAPTURE,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn window(title: &str) -> Candidate {
        Candidate {
            title: title.into(),
            class: "App".into(),
            rect: PxRect::new(10, 20, 300, 200),
            visible: true,
            ..Candidate::default()
        }
    }

    #[test]
    fn only_windows_one_can_see_and_aim_at_count() {
        let hidden = Candidate {
            visible: false,
            ..window("hidden")
        };
        let minimised = Candidate {
            minimised: true,
            ..window("minimised")
        };
        let cloaked = Candidate {
            cloaked: true,
            ..window("other desktop")
        };
        let tooltip = Candidate {
            tool: true,
            ..window("tooltip")
        };
        let overlay = Candidate {
            click_through: true,
            ..window("click-through overlay")
        };
        let quick_access = Candidate {
            excluded: true,
            ..window("Recap Quick access")
        };
        let taskbar = Candidate {
            class: "Shell_TrayWnd".into(),
            ..window("")
        };
        let wallpaper = Candidate {
            class: "Progman".into(),
            ..window("Program Manager")
        };
        let empty = Candidate {
            rect: PxRect::new(0, 0, 0, 10),
            ..window("empty")
        };
        let out = snappable(vec![
            window("top"),
            hidden,
            minimised,
            cloaked,
            tooltip,
            overlay,
            quick_access,
            taskbar,
            window("bottom"),
            wallpaper,
            empty,
        ]);
        let titles: Vec<&str> = out.iter().map(|w| w.title.as_str()).collect();
        assert_eq!(
            titles,
            ["top", "bottom"],
            "in the order listed: topmost first"
        );
        assert_eq!(out[0].rect, PxRect::new(10, 20, 300, 200));
    }
}
