//! What session this is: the platform Qt runs on, and the desktop. Read from the
//! environment, the way Qt and the desktops set it; every backend and shortcut choice
//! starts here.

use crate::DEFAULT_PLATFORMS;

/// The platform Qt runs on in this process.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum QtPlatform {
    Wayland,
    /// `xcb`: an X11 session (never Xwayland for capture: Qt only picks it when asked).
    X11,
    Windows,
    /// Tests and the `--grab` check: no display is touched.
    Offscreen,
    Other,
}

/// Which platform Qt picks here, from the environment, the way Qt does: the first entry of
/// `QT_QPA_PLATFORM` (a `;`-separated list) whose display exists. When unset: Wayland, then
/// X11 on Linux; `windows` on Windows. The one place session detection reads the platform.
pub fn qt_platform() -> QtPlatform {
    let var = |k| std::env::var_os(k).is_some_and(|v| !v.is_empty());
    resolve_platform(
        &std::env::var("QT_QPA_PLATFORM").unwrap_or_default(),
        var("WAYLAND_DISPLAY"),
        var("DISPLAY"),
        DEFAULT_PLATFORMS,
    )
}

fn resolve_platform(list: &str, wayland: bool, x11: bool, defaults: &[&'static str]) -> QtPlatform {
    let mut entries: Vec<&str> = list
        .split(';')
        .map(str::trim)
        .filter(|e| !e.is_empty())
        .collect();
    if entries.is_empty() {
        entries = defaults.to_vec();
    }
    for entry in entries {
        match entry {
            "wayland" | "wayland-egl" if wayland => return QtPlatform::Wayland,
            "xcb" if x11 => return QtPlatform::X11,
            // No display for it: Qt tries the next one.
            "wayland" | "wayland-egl" | "xcb" => {}
            "windows" => return QtPlatform::Windows,
            "offscreen" => return QtPlatform::Offscreen,
            _ => return QtPlatform::Other,
        }
    }
    QtPlatform::Other
}

/// The desktops Recap talks to directly. Also used to bind global shortcuts.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Desktop {
    Sway,
    Hyprland,
    Kde,
}

/// Which desktop this session runs, from the environment.
pub fn desktop() -> Option<Desktop> {
    let env = |k| std::env::var_os(k).is_some_and(|v| !v.is_empty());
    if env("SWAYSOCK") {
        Some(Desktop::Sway)
    } else if env("HYPRLAND_INSTANCE_SIGNATURE") {
        Some(Desktop::Hyprland)
    } else if desktop_is("KDE") {
        Some(Desktop::Kde)
    } else {
        None
    }
}

/// Whether `$XDG_CURRENT_DESKTOP` (a `:`-separated list, e.g. `ubuntu:GNOME`) names `name`.
pub fn desktop_is(name: &str) -> bool {
    std::env::var("XDG_CURRENT_DESKTOP")
        .is_ok_and(|d| d.split(':').any(|p| p.eq_ignore_ascii_case(name)))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_platform_is_picked_as_qt_does() {
        use QtPlatform::*;
        let resolve_platform =
            |list, wayland, x11| resolve_platform(list, wayland, x11, &["wayland", "xcb"]);
        assert_eq!(resolve_platform("", true, true), Wayland);
        assert_eq!(resolve_platform("", false, true), X11);
        assert_eq!(resolve_platform("xcb", true, true), X11);
        // A list falls through to the first platform whose display exists.
        assert_eq!(resolve_platform("wayland;xcb", false, true), X11);
        assert_eq!(resolve_platform(" wayland-egl ; xcb", true, true), Wayland);
        assert_eq!(resolve_platform("offscreen", true, true), Offscreen);
        assert_eq!(resolve_platform("eglfs", true, true), Other);
        assert_eq!(resolve_platform("", false, false), Other);
        assert_eq!(
            super::resolve_platform("", false, false, &["windows"]),
            Windows
        );
    }
}
