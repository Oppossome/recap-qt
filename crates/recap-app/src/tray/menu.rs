//! The tray menu: a pure model built from the settings and the recording state (architecture
//! §02 › System tray icon).

use recap_core::settings::{ShortcutAction, Shortcuts};

use crate::command::Command;

/// What the tray shows besides the menu.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct TrayState {
    pub recording: Option<Recording>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Recording {
    /// Whole seconds recorded so far.
    pub seconds: u64,
    pub paused: bool,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Entry {
    Item(Item),
    Separator(i32),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Item {
    /// Windows' id for the item (on Linux `ksni` numbers them): stable per action, so a click
    /// that races a menu change still means the same thing.
    pub id: i32,
    pub label: &'static str,
    /// `Super+Shift+R`, from Settings › Shortcuts.
    pub shortcut: Option<String>,
    pub enabled: bool,
    pub command: Command,
}

impl Entry {
    #[cfg_attr(target_os = "linux", allow(dead_code))] // Windows' popup menu only.
    pub fn id(&self) -> i32 {
        match self {
            Entry::Item(i) => i.id,
            Entry::Separator(id) => *id,
        }
    }
}

/// History does not open over a recording: the menu greys it out, a middle click does
/// nothing.
pub fn history_available(state: &TrayState) -> bool {
    state.recording.is_none()
}

/// What the icon says on hover besides "Recap": the recording and its time.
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

/// The menu for these shortcuts and this state. While recording, Stop replaces the capture
/// items. An item for a shortcut action does what that shortcut does and shows its keys.
pub fn menu(shortcuts: &Shortcuts, state: &TrayState) -> Vec<Entry> {
    let item = |id, label, command| {
        Entry::Item(Item {
            id,
            label,
            shortcut: None,
            enabled: true,
            command,
        })
    };
    let action = |id, label, action: ShortcutAction| {
        Entry::Item(Item {
            id,
            label,
            shortcut: shortcuts.get(action).map(str::to_owned),
            enabled: true,
            command: Command::for_shortcut(action),
        })
    };
    let mut out = Vec::new();
    if state.recording.is_some() {
        out.push(item(10, "Stop recording", Command::StopRecording));
    } else {
        out.push(action(1, "Capture…", ShortcutAction::CaptureMenu));
        out.push(action(2, "Screenshot", ShortcutAction::Screenshot));
        out.push(action(
            6,
            "Scrolling capture",
            ShortcutAction::ScrollingCapture,
        ));
        out.push(action(3, "Record", ShortcutAction::Record));
        out.push(action(4, "Grab text", ShortcutAction::GrabText));
        out.push(action(5, "Pick colour", ShortcutAction::PickColour));
    }
    out.push(Entry::Separator(100));
    let mut history = action(20, "History", ShortcutAction::History);
    if let Entry::Item(i) = &mut history {
        i.enabled = history_available(state);
    }
    out.push(history);
    out.push(item(21, "Settings…", Command::Settings(None)));
    out.push(Entry::Separator(101));
    out.push(item(30, "Quit Recap", Command::Quit));
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    fn items(m: &[Entry]) -> Vec<(&'static str, bool, Command)> {
        m.iter()
            .filter_map(|e| match e {
                Entry::Item(i) => Some((i.label, i.enabled, i.command.clone())),
                Entry::Separator(_) => None,
            })
            .collect()
    }

    #[test]
    fn idle_menu_lists_every_capture_mode() {
        let m = menu(&Shortcuts::default(), &TrayState::default());
        let labels: Vec<_> = items(&m).iter().map(|i| i.0).collect();
        assert_eq!(
            labels,
            [
                "Capture…",
                "Screenshot",
                "Scrolling capture",
                "Record",
                "Grab text",
                "Pick colour",
                "History",
                "Settings…",
                "Quit Recap"
            ]
        );
        assert!(items(&m).iter().all(|i| i.1));
    }

    #[test]
    fn recording_menu_offers_stop_and_greys_history() {
        let state = TrayState {
            recording: Some(Recording {
                seconds: 3,
                paused: false,
            }),
        };
        let m = menu(&Shortcuts::default(), &state);
        let it = items(&m);
        assert_eq!(it[0], ("Stop recording", true, Command::StopRecording));
        assert!(!it.iter().any(|i| matches!(i.2, Command::Capture(_))));
        assert!(!it.iter().find(|i| i.0 == "History").unwrap().1);
    }

    #[test]
    fn shortcuts_come_from_settings() {
        let mut s = Shortcuts::default();
        s.set(ShortcutAction::Screenshot, Some("Ctrl+Shift+S".into()));
        s.set(ShortcutAction::GrabText, None);
        let m = menu(&s, &TrayState::default());
        let shot = |label| {
            m.iter().find_map(|e| match e {
                Entry::Item(i) if i.label == label => Some(i.shortcut.clone()),
                _ => None,
            })
        };
        assert_eq!(shot("Screenshot"), Some(Some("Ctrl+Shift+S".into())));
        assert_eq!(shot("Grab text"), Some(None));
    }

    #[test]
    fn ids_are_unique() {
        let mut ids: Vec<i32> = menu(&Shortcuts::default(), &TrayState::default())
            .iter()
            .map(Entry::id)
            .collect();
        // The popup menu's "nothing chosen".
        ids.push(0);
        let n = ids.len();
        ids.sort();
        ids.dedup();
        assert_eq!(ids.len(), n);
    }
}
