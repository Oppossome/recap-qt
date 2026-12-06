//! The `org.kde.StatusNotifierItem` object: icon, tooltip, status and clicks. Left click
//! opens the menu (`ItemIsMenu`); middle click opens History.

use zbus::OwnedObjectPath;
use zbus::object_server::SignalEmitter;

use super::icon::{self, Pixmap};
use super::menu::{self, Recording, TrayState};
use crate::bridge::daemon::deliver;
use crate::command::Command;

pub const PATH: &str = "/StatusNotifierItem";

pub struct Item {
    status: &'static str,
    tooltip: String,
    icon: Vec<Pixmap>,
    attention: Vec<Pixmap>,
    menu: OwnedObjectPath,
    history_available: bool,
}

/// What a state change means for the panel.
#[derive(Debug, Default, PartialEq, Eq)]
pub struct Changes {
    pub status: bool,
    pub tooltip: bool,
}

impl Item {
    pub fn new(state: &TrayState, menu: &str) -> Self {
        Self {
            status: status(state),
            tooltip: tooltip(state),
            icon: icon::pixmaps(false),
            attention: icon::pixmaps(true),
            menu: OwnedObjectPath::try_from(menu).expect("a valid object path"),
            history_available: menu::history_available(state),
        }
    }

    pub fn set_state(&mut self, state: &TrayState) -> Changes {
        let (s, t) = (status(state), tooltip(state));
        let changes = Changes {
            status: s != self.status,
            tooltip: t != self.tooltip,
        };
        self.status = s;
        self.tooltip = t;
        self.history_available = menu::history_available(state);
        changes
    }
}

/// `NeedsAttention` shows the attention icon (the mark with a red dot).
pub fn status(state: &TrayState) -> &'static str {
    if state.recording.is_some() {
        "NeedsAttention"
    } else {
        "Active"
    }
}

pub fn tooltip(state: &TrayState) -> String {
    match state.recording {
        None => String::new(),
        Some(Recording { seconds, paused }) => {
            let time = recap_core::capture::format_mm_ss(std::time::Duration::from_secs(seconds));
            if paused {
                format!("Recording paused · {time}")
            } else {
                format!("Recording · {time}")
            }
        }
    }
}

#[zbus::interface(name = "org.kde.StatusNotifierItem")]
impl Item {
    #[zbus(property)]
    fn category(&self) -> &str {
        "ApplicationStatus"
    }

    #[zbus(property)]
    fn id(&self) -> &str {
        crate::APP_ID
    }

    #[zbus(property)]
    fn title(&self) -> &str {
        "Recap"
    }

    #[zbus(property)]
    fn status(&self) -> &str {
        self.status
    }

    #[zbus(property)]
    fn window_id(&self) -> i32 {
        0
    }

    /// Empty: no `recap` icon is installed into the theme, and some panels show a
    /// "missing icon" for an unknown name instead of falling back to the pixmap.
    #[zbus(property)]
    fn icon_name(&self) -> &str {
        ""
    }

    #[zbus(property)]
    fn icon_pixmap(&self) -> Vec<Pixmap> {
        self.icon.clone()
    }

    #[zbus(property)]
    fn overlay_icon_name(&self) -> &str {
        ""
    }

    #[zbus(property)]
    fn overlay_icon_pixmap(&self) -> Vec<Pixmap> {
        Vec::new()
    }

    #[zbus(property)]
    fn attention_icon_name(&self) -> &str {
        ""
    }

    #[zbus(property)]
    fn attention_icon_pixmap(&self) -> Vec<Pixmap> {
        self.attention.clone()
    }

    #[zbus(property)]
    fn attention_movie_name(&self) -> &str {
        ""
    }

    /// `(icon name, icon pixmaps, title, description)`.
    #[zbus(property)]
    fn tool_tip(&self) -> (String, Vec<Pixmap>, String, String) {
        (
            String::new(),
            Vec::new(),
            "Recap".to_owned(),
            self.tooltip.clone(),
        )
    }

    #[zbus(property)]
    fn item_is_menu(&self) -> bool {
        true
    }

    #[zbus(property)]
    fn menu(&self) -> OwnedObjectPath {
        self.menu.clone()
    }

    #[zbus(property)]
    fn icon_theme_path(&self) -> &str {
        ""
    }

    /// Left click is for the menu (`ItemIsMenu`). A host that calls this anyway gets an
    /// error, which makes Plasma and others fall back to showing the menu.
    fn activate(&self, _x: i32, _y: i32) -> zbus::fdo::Result<()> {
        Err(zbus::fdo::Error::NotSupported(
            "Recap's tray icon opens its menu".into(),
        ))
    }

    /// Middle click.
    fn secondary_activate(&self, _x: i32, _y: i32) {
        if self.history_available {
            deliver(Command::History);
        }
    }

    /// Hosts show the menu from the `Menu` property themselves.
    fn context_menu(&self, _x: i32, _y: i32) -> zbus::fdo::Result<()> {
        Err(zbus::fdo::Error::NotSupported(
            "the menu is served at /MenuBar".into(),
        ))
    }

    fn scroll(&self, _delta: i32, _orientation: &str) {}

    #[zbus(signal)]
    async fn new_title(emitter: &SignalEmitter<'_>) -> zbus::Result<()>;

    #[zbus(signal)]
    async fn new_icon(emitter: &SignalEmitter<'_>) -> zbus::Result<()>;

    #[zbus(signal)]
    async fn new_attention_icon(emitter: &SignalEmitter<'_>) -> zbus::Result<()>;

    #[zbus(signal)]
    async fn new_overlay_icon(emitter: &SignalEmitter<'_>) -> zbus::Result<()>;

    #[zbus(signal)]
    pub async fn new_tool_tip(emitter: &SignalEmitter<'_>) -> zbus::Result<()>;

    #[zbus(signal)]
    pub async fn new_status(emitter: &SignalEmitter<'_>, status: &str) -> zbus::Result<()>;
}

#[cfg(test)]
mod tests {
    use super::*;

    fn recording(seconds: u64, paused: bool) -> TrayState {
        TrayState {
            recording: Some(Recording { seconds, paused }),
        }
    }

    #[test]
    fn recording_needs_attention_and_shows_the_time() {
        assert_eq!(status(&TrayState::default()), "Active");
        assert_eq!(status(&recording(5, false)), "NeedsAttention");
        assert_eq!(tooltip(&TrayState::default()), "");
        assert_eq!(tooltip(&recording(75, false)), "Recording · 01:15");
        assert_eq!(tooltip(&recording(75, true)), "Recording paused · 01:15");
    }

    #[test]
    fn set_state_reports_only_what_changed() {
        let mut item = Item::new(&TrayState::default(), "/MenuBar");
        assert_eq!(item.set_state(&TrayState::default()), Changes::default());
        assert_eq!(
            item.set_state(&recording(1, false)),
            Changes {
                status: true,
                tooltip: true
            }
        );
        assert_eq!(
            item.set_state(&recording(2, false)),
            Changes {
                status: false,
                tooltip: true
            }
        );
    }
}
