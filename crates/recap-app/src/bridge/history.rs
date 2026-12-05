//! `History` QML singleton: the History sheet (FEATURES › 08) over the [`HistoryStore`].
//!
//! The model's rows are what the sheet lays out: a day header (`Today`, `Yesterday`,
//! `Earlier`), or a row of up to three cards. Cards travel as a JSON array so a row
//! delegate can repeat over them; the list stays a `ListView`, so only visible rows (and
//! their thumbnails) exist.
//!
//! [`HistoryStore`]: recap_core::history::HistoryStore

use std::path::Path;
use std::pin::Pin;
use std::time::SystemTime;

use cxx_qt::{CxxQtType, Threading};
use cxx_qt_lib::{
    QByteArray, QHash, QHashPair_i32_QByteArray, QJsonArray, QJsonObject, QJsonValue, QModelIndex,
    QString, QVariant,
};
use jiff::tz::TimeZone;
use recap_core::history::{DayGroup, EntryId, HistoryEntry, day_group};
use recap_core::{CaptureKind, Frame, fsutil, naming};

use crate::bridge::native;
use crate::context;

#[cxx_qt::bridge]
pub mod qobject {
    unsafe extern "C++" {
        include!(<QtCore/QAbstractListModel>);
        type QAbstractListModel;

        include!("cxx-qt-lib/qmodelindex.h");
        type QModelIndex = cxx_qt_lib::QModelIndex;
        include!("cxx-qt-lib/qvariant.h");
        type QVariant = cxx_qt_lib::QVariant;
        include!("cxx-qt-lib/qhash.h");
        type QHash_i32_QByteArray = cxx_qt_lib::QHash<cxx_qt_lib::QHashPair_i32_QByteArray>;
        include!("cxx-qt-lib/qstring.h");
        type QString = cxx_qt_lib::QString;
    }

    #[auto_cxx_name]
    extern "RustQt" {
        #[qobject]
        #[qml_element]
        #[qml_singleton]
        #[base = QAbstractListModel]
        /// The sheet is open.
        #[qproperty(bool, shown, READ, NOTIFY)]
        /// Entries in history (all kinds).
        #[qproperty(i32, count, READ, NOTIFY)]
        /// "Remember the last N" from Settings.
        #[qproperty(i32, limit, READ, NOTIFY)]
        #[qproperty(i32, pinned_count, READ, NOTIFY)]
        /// `all`, `shot`, `rec` or `gif`.
        #[qproperty(QString, filter, READ, WRITE = set_filter, NOTIFY)]
        /// Shown instead of the cards when nothing matches; empty otherwise.
        #[qproperty(QString, empty_text, READ, NOTIFY)]
        type History = super::HistoryRust;

        #[cxx_override]
        fn data(self: &History, index: &QModelIndex, role: i32) -> QVariant;
        #[cxx_override]
        fn role_names(self: &History) -> QHash_i32_QByteArray;
        #[cxx_override]
        fn row_count(self: &History, parent: &QModelIndex) -> i32;

        fn set_filter(self: Pin<&mut History>, filter: QString);

        /// Open the sheet (`H` in the Capture menu, `recap history`).
        #[qinvokable]
        fn show(self: Pin<&mut History>);
        /// Close it (`Esc`, ×, a click on the dim).
        #[qinvokable]
        fn hide(self: Pin<&mut History>);
        /// Re-read the store (also runs on every change to it).
        #[qinvokable]
        fn sync(self: Pin<&mut History>);
        /// Make the window named `object_name` a full-screen layer surface. Call before it
        /// is first shown.
        #[qinvokable]
        fn prepare_window(self: &History, object_name: &QString) -> bool;
        /// While a card is dragged out, let drops through to the windows underneath.
        #[qinvokable]
        fn set_passthrough(self: &History, object_name: &QString, on: bool);
        /// Take the keyboard (exclusive) or let it go. After a drag the sheet lets go when
        /// the drop lands and takes it back once it has slid in again: two separate
        /// changes, so the compositor really hands focus back.
        #[qinvokable]
        fn set_keyboard(self: &History, object_name: &QString, keyboard: bool);

        #[qinvokable]
        fn copy(self: Pin<&mut History>, id: i32);
        #[qinvokable]
        fn save(self: Pin<&mut History>, id: i32);
        #[qinvokable]
        fn toggle_pin(self: Pin<&mut History>, id: i32);
        /// Remove the entry; the file is kept (unless Recap owns it).
        #[qinvokable]
        fn remove(self: Pin<&mut History>, id: i32);
        #[qinvokable]
        fn show_in_folder(self: Pin<&mut History>, id: i32);
        /// Edit (screenshots) or Trim (recordings, GIFs): open the Editor or Trimmer.
        #[qinvokable]
        fn open(self: Pin<&mut History>, id: i32, action: QString);
        /// Remove every entry, pinned ones included (after the sheet asked).
        #[qinvokable]
        fn clear(self: Pin<&mut History>);
        /// "Change" in the footer: Settings › History.
        #[qinvokable]
        fn change_limit(self: Pin<&mut History>);

        /// Show a toast with `icon`; `tone` is `ok`, `info` or `error`.
        #[qsignal]
        fn toast(self: Pin<&mut History>, text: QString, icon: QString, tone: QString);
    }

    #[auto_cxx_name]
    unsafe extern "RustQt" {
        #[inherit]
        fn begin_reset_model(self: Pin<&mut History>);
        #[inherit]
        fn end_reset_model(self: Pin<&mut History>);
    }

    impl cxx_qt::Threading for History {}
    impl cxx_qt::Initialize for History {}
}

/// Cards per row (FEATURES › 08 › Sheet).
pub const COLUMNS: usize = 3;

#[derive(Debug, Clone, PartialEq)]
struct CardView {
    id: EntryId,
    kind: &'static str,
    name: String,
    info: String,
    badge: String,
    pinned: bool,
    missing: bool,
    thumb: String,
    file: String,
}

#[derive(Debug, Clone, PartialEq)]
enum Row {
    Header(&'static str),
    Cards(Vec<CardView>),
}

const ROLE_KIND: i32 = 0x100;
const ROLE_TITLE: i32 = 0x101;
const ROLE_CARDS: i32 = 0x102;

pub struct HistoryRust {
    shown: bool,
    count: i32,
    limit: i32,
    pinned_count: i32,
    filter: QString,
    empty_text: QString,
    rows: Vec<Row>,
    /// The limit last applied to the store.
    applied_limit: usize,
}

impl Default for HistoryRust {
    fn default() -> Self {
        Self {
            shown: false,
            count: 0,
            limit: 50,
            pinned_count: 0,
            filter: QString::from("all"),
            empty_text: QString::default(),
            rows: Vec::new(),
            applied_limit: 0,
        }
    }
}

fn qs(s: &str) -> QString {
    QString::from(s)
}

fn entry_id(id: i32) -> EntryId {
    id.max(0) as EntryId
}

fn kind_id(k: CaptureKind) -> &'static str {
    match k {
        CaptureKind::Screenshot => "shot",
        CaptureKind::Recording => "rec",
        CaptureKind::Gif => "gif",
    }
}

fn url(path: &Path) -> String {
    crate::bridge::quick_access::file_url(path)
}

/// The sheet's rows: day headers, then the day's cards three at a time.
fn layout(entries: &[HistoryEntry], filter: &str, check_files: bool) -> Vec<Row> {
    let now = SystemTime::now();
    let tz = TimeZone::system();
    let mut rows = Vec::new();
    let mut group: Option<DayGroup> = None;
    let mut pending: Vec<CardView> = Vec::new();
    for e in entries {
        let kind = kind_id(e.kind);
        if filter != "all" && filter != kind {
            continue;
        }
        let g = day_group(e.created, now, &tz);
        if group != Some(g) {
            if !pending.is_empty() {
                rows.push(Row::Cards(std::mem::take(&mut pending)));
            }
            rows.push(Row::Header(g.title()));
            group = Some(g);
        }
        let missing = check_files && !e.path.exists();
        pending.push(CardView {
            id: e.id,
            kind,
            name: e.name(),
            info: e.info(now, &tz),
            badge: e.badge(),
            pinned: e.pinned,
            missing,
            thumb: e.thumb.as_deref().map(url).unwrap_or_default(),
            file: if missing { String::new() } else { url(&e.path) },
        });
        if pending.len() == COLUMNS {
            rows.push(Row::Cards(std::mem::take(&mut pending)));
        }
    }
    if !pending.is_empty() {
        rows.push(Row::Cards(pending));
    }
    rows
}

fn cards_json(cards: &[CardView]) -> QJsonArray {
    let mut array = QJsonArray::default();
    for c in cards {
        let mut o = QJsonObject::default();
        let mut put = |k: &str, v: QJsonValue| o.insert(&qs(k), &v);
        put("entryId", QJsonValue::from(c.id as f64));
        put("kind", QJsonValue::from(&qs(c.kind)));
        put("name", QJsonValue::from(&qs(&c.name)));
        put("info", QJsonValue::from(&qs(&c.info)));
        put("badge", QJsonValue::from(&qs(&c.badge)));
        put("pinned", QJsonValue::from(c.pinned));
        put("missing", QJsonValue::from(c.missing));
        put("thumb", QJsonValue::from(&qs(&c.thumb)));
        put("fileUrl", QJsonValue::from(&qs(&c.file)));
        array.append(&QJsonValue::from(&o));
    }
    array
}

impl cxx_qt::Initialize for qobject::History {
    fn initialize(mut self: Pin<&mut Self>) {
        let ctx = context::get();
        self.as_mut().rust_mut().applied_limit = ctx.history_limit();
        // Follow the store (captures added on worker threads) and the limit setting.
        let thread = self.qt_thread();
        let mut store_rx = ctx.history.subscribe();
        let mut settings_rx = ctx.settings.subscribe();
        ctx.runtime.spawn(async move {
            loop {
                tokio::select! {
                    r = store_rx.changed() => if r.is_err() { break },
                    r = settings_rx.changed() => if r.is_err() { break },
                }
                if thread.queue(|h| h.refresh()).is_err() {
                    break;
                }
            }
        });
        self.sync();
    }
}

impl qobject::History {
    fn data(&self, index: &QModelIndex, role: i32) -> QVariant {
        let Some(row) = usize::try_from(index.row())
            .ok()
            .and_then(|i| self.rows.get(i))
        else {
            return QVariant::default();
        };
        match (role, row) {
            (ROLE_KIND, Row::Header(_)) => QVariant::from(&qs("header")),
            (ROLE_KIND, Row::Cards(_)) => QVariant::from(&qs("cards")),
            (ROLE_TITLE, Row::Header(t)) => QVariant::from(&qs(t)),
            (ROLE_CARDS, Row::Cards(c)) => QVariant::from(&cards_json(c)),
            (ROLE_CARDS, Row::Header(_)) => QVariant::from(&QJsonArray::default()),
            _ => QVariant::default(),
        }
    }

    fn role_names(&self) -> QHash<QHashPair_i32_QByteArray> {
        let mut roles = QHash::<QHashPair_i32_QByteArray>::default();
        roles.insert(ROLE_KIND, QByteArray::from("rowKind"));
        roles.insert(ROLE_TITLE, QByteArray::from("title"));
        roles.insert(ROLE_CARDS, QByteArray::from("cards"));
        roles
    }

    fn row_count(&self, _parent: &QModelIndex) -> i32 {
        self.rows.len() as i32
    }

    fn set_filter(mut self: Pin<&mut Self>, filter: QString) {
        if self.filter != filter {
            self.as_mut().rust_mut().filter = filter;
            self.as_mut().filter_changed();
            self.sync();
        }
    }

    fn show(mut self: Pin<&mut Self>) {
        native::set_history_shown(true);
        if !self.shown {
            self.as_mut().rust_mut().shown = true;
            self.as_mut().shown_changed();
        }
        // Files may have moved since the last look.
        self.sync();
    }

    fn hide(mut self: Pin<&mut Self>) {
        if self.shown {
            self.as_mut().rust_mut().shown = false;
            self.as_mut().shown_changed();
        }
        native::set_history_shown(false);
        // No daemon yet (milestone 10): once History is closed and nothing else is open
        // (overlay, Quick access, our clipboard), the process ends.
        native::quit_when_idle();
    }

    /// The store or Settings changed: apply a new limit, then re-read.
    fn refresh(mut self: Pin<&mut Self>) {
        let ctx = context::get();
        let limit = ctx.history_limit();
        if limit != self.applied_limit {
            self.as_mut().rust_mut().applied_limit = limit;
            let removed = ctx.history.set_limit(limit).len();
            if removed > 0 {
                let msg = format!(
                    "Removed {removed} oldest capture{} to keep the last {limit}",
                    if removed == 1 { "" } else { "s" }
                );
                self.as_mut().toast(qs(&msg), qs("trash"), qs("ok"));
            }
        }
        self.sync();
    }

    fn sync(mut self: Pin<&mut Self>) {
        let ctx = context::get();
        let entries = ctx.history.entries();
        let filter = self.filter.to_string();
        let rows = layout(&entries, &filter, self.shown);
        if rows != self.rows {
            self.as_mut().begin_reset_model();
            self.as_mut().rust_mut().rows = rows;
            self.as_mut().end_reset_model();
        }

        let count = entries.len() as i32;
        let pinned = entries.iter().filter(|e| e.pinned).count() as i32;
        let limit = ctx.history_limit() as i32;
        let empty = if entries.is_empty() {
            "History is empty. New screenshots and recordings show up here."
        } else if self.rows.is_empty() {
            "Nothing of this type in history."
        } else {
            ""
        };
        macro_rules! set {
            ($field:ident, $value:expr, $notify:ident) => {{
                let value = $value;
                if self.$field != value {
                    self.as_mut().rust_mut().$field = value;
                    self.as_mut().$notify();
                }
            }};
        }
        set!(count, count, count_changed);
        set!(pinned_count, pinned, pinned_count_changed);
        set!(limit, limit, limit_changed);
        set!(empty_text, qs(empty), empty_text_changed);
    }

    fn prepare_window(&self, object_name: &QString) -> bool {
        native::setup_layer_fullscreen(object_name, true)
    }

    fn set_passthrough(&self, object_name: &QString, on: bool) {
        native::set_input_passthrough(object_name, on);
    }

    fn set_keyboard(&self, object_name: &QString, keyboard: bool) {
        native::set_layer_keyboard(object_name, keyboard);
    }

    fn entry(&self, id: i32) -> Option<HistoryEntry> {
        context::get().history.get(entry_id(id))
    }

    fn copy(mut self: Pin<&mut Self>, id: i32) {
        let Some(e) = self.entry(id) else { return };
        if e.kind != CaptureKind::Screenshot {
            // Recordings and GIFs are copied as files.
            native::set_clipboard_url(&qs(&url(&e.path)));
            native::hold_clipboard();
            self.as_mut()
                .toast(qs("Copied file to clipboard"), qs("copy"), qs("ok"));
            return;
        }
        let frame = std::fs::read(&e.path)
            .map_err(|err| err.to_string())
            .and_then(|png| Frame::from_png(&png).map_err(|err| err.to_string()));
        match frame {
            Ok(f) if native::set_clipboard_image(&f) => {
                native::hold_clipboard();
                self.as_mut()
                    .toast(qs("Copied image to clipboard"), qs("copy"), qs("ok"));
            }
            Ok(_) => self.as_mut().toast(
                qs("Could not copy to the clipboard"),
                qs("warn"),
                qs("error"),
            ),
            Err(err) => {
                eprintln!("recap: could not read {}: {err}", e.path.display());
                self.as_mut()
                    .toast(qs("File was moved or deleted"), qs("warn"), qs("error"));
            }
        }
    }

    fn save(mut self: Pin<&mut Self>, id: i32) {
        let Some(e) = self.entry(id) else { return };
        if !e.owned {
            let msg = format!("Already saved to {}", naming::contract_tilde(&e.path));
            self.as_mut().toast(qs(&msg), qs("save"), qs("ok"));
            return;
        }
        // Copied only: save to the default folder (screenshots; recordings are never
        // copied-only).
        let ctx = context::get();
        let dir = ctx.settings.get().files.screenshots_path();
        let name = e.name();
        let p = Path::new(&name);
        let stem = p
            .file_stem()
            .map(|s| s.to_string_lossy().into_owned())
            .unwrap_or_default();
        let ext = p
            .extension()
            .map(|s| s.to_string_lossy().into_owned())
            .unwrap_or_else(|| "png".into());
        let dest = naming::unique_path(&dir, &stem, &ext);
        let written = std::fs::read(&e.path)
            .and_then(|bytes| fsutil::write_atomic(&dest, &bytes).map(|()| bytes.len() as u64));
        match written {
            Ok(bytes) => {
                ctx.history.mark_saved(e.id, dest.clone(), bytes);
                let msg = format!("Saved to {}", naming::contract_tilde(&dest));
                println!("{msg}");
                self.as_mut().toast(qs(&msg), qs("save"), qs("ok"));
            }
            Err(err) => {
                eprintln!("recap: could not save {}: {err}", dest.display());
                self.as_mut().toast(
                    qs(&format!("Could not save: {err}")),
                    qs("warn"),
                    qs("error"),
                );
            }
        }
    }

    fn toggle_pin(mut self: Pin<&mut Self>, id: i32) {
        let ctx = context::get();
        let Some((pinned, _)) = ctx.history.toggle_pin(entry_id(id), ctx.history_limit()) else {
            return;
        };
        let msg = if pinned {
            "Pinned — always kept in history"
        } else {
            "Unpinned"
        };
        self.as_mut().toast(qs(msg), qs("pin"), qs("ok"));
    }

    fn remove(mut self: Pin<&mut Self>, id: i32) {
        let Some(e) = context::get().history.remove(entry_id(id)) else {
            return;
        };
        let msg = if e.owned {
            "Removed from history"
        } else {
            "Removed from history · the file is kept"
        };
        self.as_mut().toast(qs(msg), qs("trash"), qs("ok"));
    }

    fn show_in_folder(mut self: Pin<&mut Self>, id: i32) {
        let Some(e) = self.entry(id) else { return };
        show_in_folder(&e.path);
        let dir = e.path.parent().unwrap_or(Path::new("/"));
        let msg = format!("Showing {}", naming::contract_tilde(dir));
        self.as_mut().toast(qs(&msg), qs("folder"), qs("ok"));
    }

    fn open(mut self: Pin<&mut Self>, id: i32, action: QString) {
        if action.to_string() == "trim"
            && let Some(e) = self.entry(id)
            && e.kind != CaptureKind::Screenshot
        {
            if e.path.is_file() {
                crate::bridge::windows::open_trimmer(e.path.clone());
                // Out of the way: the Trimmer is a normal window.
                self.as_mut().hide();
            } else {
                self.as_mut()
                    .toast(qs("File was moved or deleted"), qs("warn"), qs("error"));
            }
            return;
        }
        if action.to_string() == "edit"
            && let Some(e) = self.entry(id)
            && e.kind == CaptureKind::Screenshot
        {
            match native::load_image(&e.path) {
                Some(frame) => {
                    crate::bridge::windows::open_editor(crate::bridge::windows::EditorInput {
                        frame: std::sync::Arc::new(frame),
                        name: e.name(),
                    });
                    // Out of the way: the Editor is a normal window.
                    self.as_mut().hide();
                }
                None => {
                    self.as_mut()
                        .toast(qs("File was moved or deleted"), qs("warn"), qs("error"))
                }
            }
            return;
        }
        // Anything else (an action the card does not have) does nothing.
        eprintln!("recap: no {action} for this capture");
    }

    fn clear(mut self: Pin<&mut Self>) {
        context::get().history.clear();
        self.as_mut()
            .toast(qs("History cleared"), qs("trash"), qs("ok"));
    }

    /// The sheet closes (it covers the screen) and Settings opens at History.
    fn change_limit(self: Pin<&mut Self>) {
        self.hide();
        crate::bridge::windows::open_settings("history");
    }
}

/// Open the file manager with `path` selected (org.freedesktop.FileManager1), or at least
/// its folder.
pub fn show_in_folder(path: &Path) {
    let file_url = url(path);
    let dir = path.parent().unwrap_or(Path::new("/")).to_owned();
    std::thread::spawn(move || {
        let selected = std::process::Command::new("dbus-send")
            .args([
                "--session",
                "--print-reply",
                "--dest=org.freedesktop.FileManager1",
                "--type=method_call",
                "/org/freedesktop/FileManager1",
                "org.freedesktop.FileManager1.ShowItems",
                &format!("array:string:{file_url}"),
                "string:",
            ])
            .stdout(std::process::Stdio::null())
            .stderr(std::process::Stdio::null())
            .status()
            .is_ok_and(|s| s.success());
        if !selected {
            let _ = std::process::Command::new("xdg-open").arg(&dir).status();
        }
    });
}

#[cfg(test)]
mod tests {
    use super::*;
    use recap_core::PxSize;
    use recap_core::history::{HistoryStore, NewEntry};
    use std::time::Duration;

    fn store(kinds: &[CaptureKind]) -> HistoryStore {
        let s = HistoryStore::in_memory();
        for (i, k) in kinds.iter().enumerate() {
            s.add(
                NewEntry {
                    kind: *k,
                    path: format!("/x/{i}.png").into(),
                    owned: false,
                    size: PxSize::new(1, 1),
                    bytes: 1,
                    duration: None,
                    created: SystemTime::now() - Duration::from_secs(i as u64),
                },
                100,
            );
        }
        s
    }

    #[test]
    fn rows_of_three_under_a_header() {
        let s = store(&[CaptureKind::Screenshot; 7]);
        let rows = layout(&s.entries(), "all", false);
        assert!(matches!(rows[0], Row::Header("Today")));
        let sizes: Vec<usize> = rows
            .iter()
            .filter_map(|r| match r {
                Row::Cards(c) => Some(c.len()),
                Row::Header(_) => None,
            })
            .collect();
        assert_eq!(sizes, [3, 3, 1]);
    }

    #[test]
    fn filter_keeps_one_kind() {
        let s = store(&[
            CaptureKind::Screenshot,
            CaptureKind::Gif,
            CaptureKind::Screenshot,
        ]);
        let rows = layout(&s.entries(), "gif", false);
        assert_eq!(rows.len(), 2);
        let Row::Cards(c) = &rows[1] else {
            panic!("cards row")
        };
        assert_eq!(c[0].kind, "gif");
        assert!(layout(&s.entries(), "rec", false).is_empty());
    }

    #[test]
    fn missing_files_are_marked_only_when_checked() {
        let s = store(&[CaptureKind::Screenshot]);
        let Row::Cards(c) = &layout(&s.entries(), "all", true)[1] else {
            panic!("cards row")
        };
        assert!(c[0].missing);
        assert!(c[0].file.is_empty(), "nothing to drag out");
        let Row::Cards(c) = &layout(&s.entries(), "all", false)[1] else {
            panic!("cards row")
        };
        assert!(!c[0].missing);
    }
}
