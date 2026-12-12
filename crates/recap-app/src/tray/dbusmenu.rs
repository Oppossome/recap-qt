//! The `com.canonical.dbusmenu` object that serves the tray menu.

use recap_core::sync::MutexExt;
use std::collections::HashMap;
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use zbus::object_server::SignalEmitter;
use zbus::{OwnedVariant, Type, Variant};

use super::menu::Entry;
use crate::bridge::daemon::deliver;
use crate::command::Command;

/// `Super+Shift+R` → `[["Super", "Shift", "R"]]` (dbusmenu `shortcut`: one key chord).
pub fn dbusmenu_shortcut(combo: &str) -> Vec<Vec<String>> {
    let keys = combo
        .split('+')
        .map(|k| match k {
            "Ctrl" => "Control".to_owned(),
            k => k.to_owned(),
        })
        .collect();
    vec![keys]
}

fn ov<'a>(v: impl Into<Variant<'a>>) -> OwnedVariant {
    OwnedVariant::try_from(v.into()).expect("menu properties hold no file descriptors")
}

/// An entry's dbusmenu properties. Defaults (`enabled`, `visible`, type `standard`) are
/// left out, as the spec allows.
fn properties(entry: &Entry) -> HashMap<String, OwnedVariant> {
    let mut p = HashMap::new();
    match entry {
        Entry::Separator(_) => {
            p.insert("type".to_owned(), ov("separator"));
        }
        Entry::Item(i) => {
            // `_` marks a mnemonic in dbusmenu labels.
            p.insert("label".to_owned(), ov(i.label.replace('_', "__")));
            if !i.enabled {
                p.insert("enabled".to_owned(), ov(false));
            }
            if let Some(s) = &i.shortcut {
                p.insert("shortcut".to_owned(), ov(dbusmenu_shortcut(s)));
            }
        }
    }
    p
}

fn filtered(
    mut props: HashMap<String, OwnedVariant>,
    names: &[String],
) -> HashMap<String, OwnedVariant> {
    if !names.is_empty() {
        props.retain(|k, _| names.contains(k));
    }
    props
}

/// dbusmenu's recursive layout node, `(ia{sv}av)`.
#[derive(Debug, Clone, serde::Serialize, Type, zbus::Variant, zbus::OwnedVariant)]
pub struct Layout {
    pub id: i32,
    pub properties: HashMap<String, OwnedVariant>,
    pub children: Vec<OwnedVariant>,
}

pub const ROOT: i32 = 0;

/// How long after the menu closes a capture waits, so the panel has finished fading it out
/// and repainted without it.
const SETTLE: Duration = Duration::from_millis(300);
/// A capture is dispatched after this even if the panel never says the menu closed.
const CLOSE_TIMEOUT: Duration = Duration::from_millis(500);
/// A `closed` this recent counts for a click that arrives just after it.
const RECENT_CLOSE: Duration = Duration::from_millis(150);

/// Clicks waiting for the menu to close (architecture §02 › Freezing after a tray click).
#[derive(Default)]
struct Clicks {
    pending: Option<(Command, u64)>,
    next_token: u64,
    last_closed: Option<Instant>,
}

pub struct DbusMenu {
    entries: Vec<Entry>,
    revision: u32,
    clicks: Arc<Mutex<Clicks>>,
}

impl DbusMenu {
    pub fn new(entries: Vec<Entry>) -> Self {
        Self {
            entries,
            revision: 1,
            clicks: Arc::default(),
        }
    }

    /// Replace the menu. Returns the new revision when it changed.
    pub fn set_entries(&mut self, entries: Vec<Entry>) -> Option<u32> {
        if entries == self.entries {
            return None;
        }
        self.entries = entries;
        self.revision += 1;
        Some(self.revision)
    }

    fn entry(&self, id: i32) -> Option<&Entry> {
        self.entries.iter().find(|e| e.id() == id)
    }

    fn props_of(&self, id: i32) -> Option<HashMap<String, OwnedVariant>> {
        if id == ROOT {
            let mut p = HashMap::new();
            p.insert("children-display".to_owned(), ov("submenu"));
            return Some(p);
        }
        self.entry(id).map(properties)
    }

    fn layout(&self, parent: i32, depth: i32, names: &[String]) -> Option<Layout> {
        let own = filtered(self.props_of(parent)?, names);
        let children = if parent == ROOT && depth != 0 {
            self.entries
                .iter()
                .map(|e| {
                    ov(Layout {
                        id: e.id(),
                        properties: filtered(properties(e), names),
                        children: Vec::new(),
                    })
                })
                .collect()
        } else {
            Vec::new()
        };
        Some(Layout {
            id: parent,
            properties: own,
            children,
        })
    }

    fn handle_event(&self, id: i32, event: &str) {
        match event {
            "clicked" => {
                let Some(Entry::Item(item)) = self.entry(id) else {
                    return;
                };
                if !item.enabled {
                    return;
                }
                click(&self.clicks, item.command.clone());
            }
            "closed" if id == ROOT => closed(&self.clicks),
            _ => {}
        }
    }
}

fn dispatch_after(delay: Duration, cmd: Command) {
    crate::context::get().runtime.spawn(async move {
        tokio::time::sleep(delay).await;
        deliver(cmd);
    });
}

/// Commands that freeze the screens wait for the menu to be gone from them; everything
/// else runs at once.
fn click(clicks: &Arc<Mutex<Clicks>>, cmd: Command) {
    if !cmd.freezes_screens() {
        deliver(cmd);
        return;
    }
    let mut c = clicks.locked();
    if c.last_closed.is_some_and(|t| t.elapsed() < RECENT_CLOSE) {
        c.last_closed = None;
        dispatch_after(SETTLE, cmd);
        return;
    }
    c.next_token += 1;
    let token = c.next_token;
    c.pending = Some((cmd, token));
    let clicks = clicks.clone();
    crate::context::get().runtime.spawn(async move {
        tokio::time::sleep(CLOSE_TIMEOUT).await;
        let mut c = clicks.locked();
        if c.pending.as_ref().is_some_and(|(_, t)| *t == token)
            && let Some((cmd, _)) = c.pending.take()
        {
            deliver(cmd);
        }
    });
}

fn closed(clicks: &Arc<Mutex<Clicks>>) {
    let mut c = clicks.locked();
    match c.pending.take() {
        Some((cmd, _)) => dispatch_after(SETTLE, cmd),
        None => c.last_closed = Some(Instant::now()),
    }
}

type Properties = HashMap<String, OwnedVariant>;

#[zbus::interface(name = "com.canonical.dbusmenu")]
impl DbusMenu {
    #[zbus(property)]
    fn version(&self) -> u32 {
        3
    }

    #[zbus(property)]
    fn text_direction(&self) -> &str {
        "ltr"
    }

    #[zbus(property)]
    fn status(&self) -> &str {
        "normal"
    }

    #[zbus(property)]
    fn icon_theme_path(&self) -> Vec<String> {
        Vec::new()
    }

    #[zbus(out_args("revision", "layout"))]
    fn get_layout(
        &self,
        parent_id: i32,
        recursion_depth: i32,
        property_names: Vec<String>,
    ) -> zbus::fdo::Result<(u32, Layout)> {
        let layout = self
            .layout(parent_id, recursion_depth, &property_names)
            .ok_or_else(|| zbus::fdo::Error::InvalidArgs(format!("no menu item {parent_id}")))?;
        Ok((self.revision, layout))
    }

    fn get_group_properties(
        &self,
        ids: Vec<i32>,
        property_names: Vec<String>,
    ) -> Vec<(i32, Properties)> {
        let ids = if ids.is_empty() {
            std::iter::once(ROOT)
                .chain(self.entries.iter().map(Entry::id))
                .collect()
        } else {
            ids
        };
        ids.into_iter()
            .filter_map(|id| Some((id, filtered(self.props_of(id)?, &property_names))))
            .collect()
    }

    fn get_property(&self, id: i32, name: &str) -> zbus::fdo::Result<OwnedVariant> {
        self.props_of(id)
            .and_then(|mut p| p.remove(name))
            .ok_or_else(|| zbus::fdo::Error::InvalidArgs(format!("no property {name} on {id}")))
    }

    fn event(&self, id: i32, event_id: &str, _data: OwnedVariant, _timestamp: u32) {
        self.handle_event(id, event_id);
    }

    /// Returns the ids that were not found.
    fn event_group(&self, events: Vec<(i32, String, OwnedVariant, u32)>) -> Vec<i32> {
        let mut missing = Vec::new();
        for (id, event, ..) in events {
            if id != ROOT && self.entry(id).is_none() {
                missing.push(id);
            } else {
                self.handle_event(id, &event);
            }
        }
        missing
    }

    /// The menu is always up to date: nothing to refresh before it shows.
    fn about_to_show(&self, _id: i32) -> bool {
        false
    }

    #[zbus(out_args("updates_needed", "id_errors"))]
    fn about_to_show_group(&self, _ids: Vec<i32>) -> (Vec<i32>, Vec<i32>) {
        (Vec::new(), Vec::new())
    }

    #[zbus(signal)]
    pub async fn layout_updated(
        emitter: &SignalEmitter<'_>,
        revision: u32,
        parent: i32,
    ) -> zbus::Result<()>;

    #[zbus(signal)]
    async fn items_properties_updated(
        emitter: &SignalEmitter<'_>,
        updated_props: Vec<(i32, Properties)>,
        removed_props: Vec<(i32, Vec<String>)>,
    ) -> zbus::Result<()>;

    #[zbus(signal)]
    async fn item_activation_requested(
        emitter: &SignalEmitter<'_>,
        id: i32,
        timestamp: u32,
    ) -> zbus::Result<()>;
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::tray::menu::{Recording, TrayState, menu};
    use recap_core::settings::Shortcuts;

    #[test]
    fn shortcuts_name_keys_as_dbusmenu_does() {
        assert_eq!(
            dbusmenu_shortcut("Ctrl+Shift+S"),
            [vec!["Control".to_owned(), "Shift".into(), "S".into()]]
        );
    }

    #[test]
    fn layout_has_the_dbusmenu_signature() {
        assert_eq!(Layout::SIGNATURE.to_string(), "(ia{sv}av)");
        let served = DbusMenu::new(menu(&Shortcuts::default(), &TrayState::default()));
        let root = served.layout(ROOT, -1, &[]).unwrap();
        assert_eq!(root.children.len(), served.entries.len());
        assert_eq!(root.children[0].value_signature().to_string(), "(ia{sv}av)");
        // Depth 0: the node alone.
        assert!(served.layout(ROOT, 0, &[]).unwrap().children.is_empty());
        assert!(served.layout(999, -1, &[]).is_none());
    }

    #[test]
    fn set_entries_bumps_the_revision_only_on_change() {
        let mut served = DbusMenu::new(menu(&Shortcuts::default(), &TrayState::default()));
        assert_eq!(
            served.set_entries(menu(&Shortcuts::default(), &TrayState::default())),
            None
        );
        let rec = TrayState {
            recording: Some(Recording {
                seconds: 0,
                paused: false,
            }),
        };
        let first = served
            .set_entries(menu(&Shortcuts::default(), &rec))
            .expect("a change bumps the revision");
        let second = served
            .set_entries(menu(&Shortcuts::default(), &TrayState::default()))
            .expect("a change bumps the revision");
        assert!(second > first);
    }
}
