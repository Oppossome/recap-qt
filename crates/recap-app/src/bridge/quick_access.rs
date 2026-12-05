//! `QuickAccess` QML singleton: a list model over the controller's Quick access cards
//! (FEATURES › 05), plus the card actions.
//!
//! The controller owns the cards; [`sync`](qobject::QuickAccess::sync) diffs them into the
//! model's rows so delegates (and their animations) survive changes. Card ids are passed to
//! QML as `i32`.

use std::collections::{HashMap, HashSet};
use std::path::{Path, PathBuf};
use std::pin::Pin;
use std::sync::Arc;
use std::time::SystemTime;

use cxx_qt::{CxxQtType, Threading};
use cxx_qt_lib::{
    QByteArray, QHash, QHashPair_i32_QByteArray, QList, QModelIndex, QString, QUrl, QVariant,
};
use recap_core::quick_access::{Card, CardId};
use recap_core::settings::Corner;
use recap_core::{Capture, CaptureKind, Frame, PxSize, fsutil, naming};

use crate::bridge::native;
use crate::context;
use crate::controller;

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
        include!("cxx-qt-lib/qlist.h");
        type QList_i32 = cxx_qt_lib::QList<i32>;
        include!("cxx-qt-lib/qstring.h");
        type QString = cxx_qt_lib::QString;
    }

    #[auto_cxx_name]
    extern "RustQt" {
        #[qobject]
        #[qml_element]
        #[qml_singleton]
        #[base = QAbstractListModel]
        #[qproperty(i32, count, READ, NOTIFY)]
        /// Screen index to show on (`Qt.application.screens`).
        #[qproperty(i32, screen, READ, NOTIFY)]
        /// Bottom-right corner instead of bottom-left.
        #[qproperty(bool, right, READ, NOTIFY)]
        /// Auto-dismiss countdown; 0 = never.
        #[qproperty(i32, auto_dismiss_ms, READ, NOTIFY)]
        type QuickAccess = super::QuickAccessRust;

        #[cxx_override]
        fn data(self: &QuickAccess, index: &QModelIndex, role: i32) -> QVariant;
        #[cxx_override]
        fn role_names(self: &QuickAccess) -> QHash_i32_QByteArray;
        #[cxx_override]
        fn row_count(self: &QuickAccess, parent: &QModelIndex) -> i32;

        /// Pick up changes from the controller (new captures, settings).
        #[qinvokable]
        fn sync(self: Pin<&mut QuickAccess>);
        /// Refresh the "time ago" in the info lines.
        #[qinvokable]
        fn tick(self: Pin<&mut QuickAccess>);
        /// Make the window named `object_name` a layer-shell surface in the corner. Call
        /// before it is first shown.
        #[qinvokable]
        fn prepare_window(self: &QuickAccess, object_name: &QString) -> bool;

        #[qinvokable]
        fn copy(self: Pin<&mut QuickAccess>, id: i32);
        #[qinvokable]
        fn save(self: Pin<&mut QuickAccess>, id: i32);
        #[qinvokable]
        fn dismiss(self: Pin<&mut QuickAccess>, id: i32);
        #[qinvokable]
        fn toggle_pin(self: Pin<&mut QuickAccess>, id: i32);
        /// Edit (screenshots) or Trim (recordings, GIFs): open the Editor or Trimmer.
        #[qinvokable]
        fn open(self: Pin<&mut QuickAccess>, id: i32, action: QString);
        /// `file://` URL for drag-out, or empty while the file is being written.
        #[qinvokable]
        fn file_url(self: &QuickAccess, id: i32) -> QString;

        /// Show a toast with `icon`; `tone` is `ok`, `info` or `error`.
        #[qsignal]
        fn toast(self: Pin<&mut QuickAccess>, text: QString, icon: QString, tone: QString);
    }

    #[auto_cxx_name]
    unsafe extern "RustQt" {
        #[inherit]
        fn begin_insert_rows(
            self: Pin<&mut QuickAccess>,
            parent: &QModelIndex,
            first: i32,
            last: i32,
        );
        #[inherit]
        fn end_insert_rows(self: Pin<&mut QuickAccess>);
        #[inherit]
        fn begin_remove_rows(
            self: Pin<&mut QuickAccess>,
            parent: &QModelIndex,
            first: i32,
            last: i32,
        );
        #[inherit]
        fn end_remove_rows(self: Pin<&mut QuickAccess>);
        #[inherit]
        fn index(self: &QuickAccess, row: i32, column: i32, parent: &QModelIndex) -> QModelIndex;
        #[inherit]
        #[qsignal]
        fn data_changed(
            self: Pin<&mut QuickAccess>,
            top_left: &QModelIndex,
            bottom_right: &QModelIndex,
            roles: &QList_i32,
        );
    }

    impl cxx_qt::Threading for QuickAccess {}
}

/// What one row shows. Compared on sync to emit `dataChanged` only for real changes.
#[derive(Debug, Clone, PartialEq)]
struct Row {
    id: CardId,
    kind: &'static str,
    name: String,
    info: String,
    badge: String,
    pinned: bool,
    saved: bool,
    has_file: bool,
    /// `file://` URL of the small picture shown while dragging; empty until written.
    drag_image: String,
}

impl Row {
    fn of(card: &Card, now: SystemTime) -> Self {
        Self {
            id: card.id,
            kind: match card.capture.kind() {
                CaptureKind::Screenshot => "shot",
                CaptureKind::Recording => "rec",
                CaptureKind::Gif => "gif",
            },
            name: card.name.clone(),
            info: card.info(now),
            badge: card.capture.badge(),
            pinned: card.pinned,
            saved: card.is_saved(),
            has_file: card.file.is_some(),
            drag_image: String::new(),
        }
    }
}

const ROLE_ID: i32 = 0x100;
const ROLE_KIND: i32 = 0x101;
const ROLE_NAME: i32 = 0x102;
const ROLE_INFO: i32 = 0x103;
const ROLE_BADGE: i32 = 0x104;
const ROLE_PINNED: i32 = 0x105;
const ROLE_SAVED: i32 = 0x106;
const ROLE_HAS_FILE: i32 = 0x107;
const ROLE_DRAG_IMAGE: i32 = 0x108;

pub struct QuickAccessRust {
    count: i32,
    screen: i32,
    right: bool,
    auto_dismiss_ms: i32,
    rows: Vec<Row>,
    /// Cards whose drag-out file is being written.
    writing: HashSet<CardId>,
    /// Drag pictures: being written, and written.
    drawing: HashSet<CardId>,
    drag_images: HashMap<CardId, String>,
}

impl Default for QuickAccessRust {
    fn default() -> Self {
        Self {
            count: 0,
            screen: 0,
            right: false,
            auto_dismiss_ms: 10_000,
            rows: Vec::new(),
            writing: HashSet::new(),
            drawing: HashSet::new(),
            drag_images: HashMap::new(),
        }
    }
}

fn card_id(id: i32) -> CardId {
    id.max(0) as CardId
}

fn qs(s: &str) -> QString {
    QString::from(s)
}

/// Delete the session copies and drag pictures of cards that left.
pub fn discard_files(cards: &[Card]) {
    for c in cards {
        let _ = std::fs::remove_file(drag_image_path(c.id));
        if let Some(t) = &c.temp_file {
            let _ = std::fs::remove_file(t);
            if let Some(dir) = t.parent() {
                let _ = std::fs::remove_dir(dir);
            }
        }
    }
}

/// This process's folder for Quick access files.
pub fn session_dir() -> PathBuf {
    naming::runtime_dir()
        .join("quick-access")
        .join(std::process::id().to_string())
}

/// Where a session copy of card `id` goes: its own folder, so the file keeps the name the
/// card shows when it is dropped into another app.
fn temp_path(id: CardId, name: &str) -> PathBuf {
    session_dir().join(id.to_string()).join(name)
}

/// The picture shown under the pointer while card `id` is dragged.
fn drag_image_path(id: CardId) -> PathBuf {
    session_dir().join(format!("drag-{id}.png"))
}

/// Drag picture size in device pixels: 2× the 128 × 80 it is shown at, sharp on HiDPI.
const DRAG_IMAGE_SIZE: PxSize = PxSize::new(256, 160);

pub fn file_url(path: &Path) -> String {
    QUrl::from_local_file(&QString::from(&path.to_string_lossy().into_owned()))
        .to_qstring()
        .to_string()
}

impl qobject::QuickAccess {
    fn data(&self, index: &QModelIndex, role: i32) -> QVariant {
        let Some(row) = usize::try_from(index.row())
            .ok()
            .and_then(|i| self.rows.get(i))
        else {
            return QVariant::default();
        };
        match role {
            ROLE_ID => QVariant::from(&(row.id as i32)),
            ROLE_KIND => QVariant::from(&qs(row.kind)),
            ROLE_NAME => QVariant::from(&qs(&row.name)),
            ROLE_INFO => QVariant::from(&qs(&row.info)),
            ROLE_BADGE => QVariant::from(&qs(&row.badge)),
            ROLE_PINNED => QVariant::from(&row.pinned),
            ROLE_SAVED => QVariant::from(&row.saved),
            ROLE_HAS_FILE => QVariant::from(&row.has_file),
            ROLE_DRAG_IMAGE => QVariant::from(&qs(&row.drag_image)),
            _ => QVariant::default(),
        }
    }

    fn role_names(&self) -> QHash<QHashPair_i32_QByteArray> {
        let mut roles = QHash::<QHashPair_i32_QByteArray>::default();
        for (role, name) in [
            (ROLE_ID, "cardId"),
            (ROLE_KIND, "kind"),
            (ROLE_NAME, "name"),
            (ROLE_INFO, "info"),
            (ROLE_BADGE, "badge"),
            (ROLE_PINNED, "pinned"),
            (ROLE_SAVED, "saved"),
            (ROLE_HAS_FILE, "hasFile"),
            (ROLE_DRAG_IMAGE, "dragImage"),
        ] {
            roles.insert(role, QByteArray::from(name));
        }
        roles
    }

    fn row_count(&self, _parent: &QModelIndex) -> i32 {
        self.rows.len() as i32
    }

    fn sync(mut self: Pin<&mut Self>) {
        let now = SystemTime::now();
        let (mut rows, screen, toast, needs_file, thumbs) = controller::with(|c| {
            // Newest first: row 0 is the card nearest the corner (the list lays out from the
            // bottom, so a card leaving only moves the ones above it).
            let rows: Vec<Row> = c
                .quick()
                .cards()
                .iter()
                .rev()
                .map(|k| Row::of(k, now))
                .collect();
            let thumbs: Vec<(CardId, Arc<Frame>)> = c
                .quick()
                .cards()
                .iter()
                .filter_map(|k| Some((k.id, k.thumb.clone()?)))
                .collect();
            let needs_file: Vec<(CardId, String, Arc<Frame>)> = c
                .quick()
                .cards()
                .iter()
                .filter(|k| k.file.is_none())
                .filter_map(|k| match &k.capture {
                    Capture::Image { frame, .. } => Some((k.id, k.name.clone(), frame.clone())),
                    _ => None,
                })
                .collect();
            (
                rows,
                c.quick_screen() as i32,
                c.take_quick_toast(),
                needs_file,
                thumbs,
            )
        });
        // Cards that left take their drag pictures with them.
        let live: HashSet<CardId> = rows.iter().map(|r| r.id).collect();
        self.as_mut()
            .rust_mut()
            .drag_images
            .retain(|id, _| live.contains(id));
        for r in &mut rows {
            if let Some(url) = self.drag_images.get(&r.id) {
                r.drag_image = url.clone();
            }
        }

        // Removals, from the end so earlier indices stay valid.
        let keep: HashSet<CardId> = rows.iter().map(|r| r.id).collect();
        for i in (0..self.rows.len()).rev() {
            if !keep.contains(&self.rows[i].id) {
                let parent = QModelIndex::default();
                self.as_mut().begin_remove_rows(&parent, i as i32, i as i32);
                self.as_mut().rust_mut().rows.remove(i);
                self.as_mut().end_remove_rows();
            }
        }
        // Updates to rows that stayed (same order: cards are only added as the newest).
        for i in 0..self.rows.len() {
            let Some(new) = rows.iter().find(|r| r.id == self.rows[i].id) else {
                continue;
            };
            if *new != self.rows[i] {
                self.as_mut().rust_mut().rows[i] = new.clone();
                let idx = self.index(i as i32, 0, &QModelIndex::default());
                self.as_mut()
                    .data_changed(&idx, &idx, &QList::<i32>::default());
            }
        }
        // New cards at the start (newest first).
        let known: HashSet<CardId> = self.rows.iter().map(|r| r.id).collect();
        let added: Vec<Row> = rows
            .into_iter()
            .filter(|r| !known.contains(&r.id))
            .collect();
        if !added.is_empty() {
            let last = added.len() as i32 - 1;
            self.as_mut()
                .begin_insert_rows(&QModelIndex::default(), 0, last);
            self.as_mut().rust_mut().rows.splice(0..0, added);
            self.as_mut().end_insert_rows();
        }

        let settings = context::get().settings.get();
        let qa = &settings.quick_access;
        let count = self.rows.len() as i32;
        let right = qa.corner == Corner::BottomRight;
        let auto_ms = qa
            .auto_dismiss
            .duration()
            .map_or(0, |d| d.as_millis() as i32);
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
        set!(screen, screen, screen_changed);
        set!(right, right, right_changed);
        set!(auto_dismiss_ms, auto_ms, auto_dismiss_ms_changed);
        native::set_cards_shown(count > 0);

        if let Some((text, icon)) = toast {
            self.as_mut().toast(qs(&text), qs(icon), qs("ok"));
        }
        for (id, name, frame) in needs_file {
            self.as_mut().write_file(id, name, frame);
        }
        for (id, thumb) in thumbs {
            self.as_mut().write_drag_image(id, thumb);
        }
    }

    /// Write the small PNG shown under the pointer while a card is dragged. A file, not a
    /// `grabToImage` result: `Drag` asks for a scaled image, which grabbed images refuse.
    fn write_drag_image(mut self: Pin<&mut Self>, id: CardId, thumb: Arc<Frame>) {
        if self.drag_images.contains_key(&id) || !self.as_mut().rust_mut().drawing.insert(id) {
            return;
        }
        let thread = self.qt_thread();
        context::get().runtime.spawn_blocking(move || {
            let path = drag_image_path(id);
            let result = thumb
                .thumbnail(DRAG_IMAGE_SIZE)
                .to_png()
                .map_err(|e| e.to_string())
                .and_then(|png| fsutil::write_atomic(&path, &png).map_err(|e| e.to_string()));
            let _ = thread.queue(move |mut qa| {
                qa.as_mut().rust_mut().drawing.remove(&id);
                match result {
                    Ok(()) if controller::with(|c| c.quick().get(id).is_some()) => {
                        qa.as_mut()
                            .rust_mut()
                            .drag_images
                            .insert(id, file_url(&path));
                        qa.sync();
                    }
                    // The card left meanwhile.
                    Ok(()) => {
                        let _ = std::fs::remove_file(&path);
                    }
                    // Dragging still works, just without a picture.
                    Err(e) => eprintln!("recap: could not write {}: {e}", path.display()),
                }
            });
        });
    }

    /// Write a session copy of an unsaved capture so it can be dragged out, and learn its
    /// size for the info line.
    fn write_file(mut self: Pin<&mut Self>, id: CardId, name: String, frame: Arc<Frame>) {
        if !self.as_mut().rust_mut().writing.insert(id) {
            return;
        }
        let thread = self.qt_thread();
        context::get().runtime.spawn_blocking(move || {
            let path = temp_path(id, &name);
            let result = frame.to_png().map_err(|e| e.to_string()).and_then(|png| {
                fsutil::write_atomic(&path, &png)
                    .map(|()| png.len() as u64)
                    .map_err(|e| e.to_string())
            });
            let _ = thread.queue(move |mut qa| {
                qa.as_mut().rust_mut().writing.remove(&id);
                match result {
                    Ok(bytes) => {
                        let kept = controller::with(|c| {
                            c.quick_mut(|q| q.set_temp_file(id, path.clone(), bytes))
                        });
                        if !kept {
                            // The card left while the file was written.
                            let _ = std::fs::remove_file(&path);
                        }
                        qa.sync();
                    }
                    Err(e) => eprintln!("recap: could not write {}: {e}", path.display()),
                }
            });
        });
    }

    fn tick(self: Pin<&mut Self>) {
        self.sync();
    }

    fn prepare_window(&self, object_name: &QString) -> bool {
        native::setup_layer_window(object_name, self.right, 22)
    }

    fn copy(mut self: Pin<&mut Self>, id: i32) {
        let frame = controller::with(|c| match &c.quick().get(card_id(id))?.capture {
            Capture::Image { frame, .. } => Some(frame.clone()),
            _ => None,
        });
        let Some(frame) = frame else {
            // Recordings and GIFs are copied as files.
            let file = controller::with(|c| {
                c.quick()
                    .get(card_id(id))?
                    .capture
                    .path()
                    .map(Path::to_owned)
            });
            if let Some(p) = file {
                copy_file(self.as_mut(), &p);
            }
            return;
        };
        if native::set_clipboard_image(&frame) {
            native::hold_clipboard();
            self.as_mut()
                .toast(qs("Copied image to clipboard"), qs("copy"), qs("ok"));
        } else {
            self.as_mut().toast(
                qs("Could not copy to the clipboard"),
                qs("warn"),
                qs("error"),
            );
        }
    }

    fn save(mut self: Pin<&mut Self>, id: i32) {
        let id = card_id(id);
        let Some(card) = controller::with(|c| c.quick().get(id).cloned()) else {
            return;
        };
        if let Some(path) = card.capture.path() {
            let msg = format!("Already saved to {}", naming::contract_tilde(path));
            self.as_mut().toast(qs(&msg), qs("save"), qs("ok"));
            return;
        }
        let Capture::Image { frame, .. } = &card.capture else {
            return;
        };
        let dest = unused_path(&card.save_path);
        let written = match &card.temp_file {
            // The PNG is already encoded: copy it.
            Some(t) => std::fs::read(t)
                .and_then(|png| fsutil::write_atomic(&dest, &png).map(|()| png.len() as u64))
                .map_err(|e| e.to_string()),
            None => frame.to_png().map_err(|e| e.to_string()).and_then(|png| {
                fsutil::write_atomic(&dest, &png)
                    .map(|()| png.len() as u64)
                    .map_err(|e| e.to_string())
            }),
        };
        match written {
            Ok(bytes) => {
                controller::with(|c| c.quick_mut(|q| q.mark_saved(id, dest.clone(), bytes)));
                // History follows: its entry now points at the saved file (and drops
                // Recap's copy), or the capture is added now if copies were not kept.
                match card.history_id {
                    Some(entry) => {
                        context::get()
                            .history
                            .mark_saved(entry, dest.clone(), bytes);
                    }
                    None if !context::get().settings.get().history.keep_copied => {
                        let name = dest
                            .file_name()
                            .map(|n| n.to_string_lossy().into_owned())
                            .unwrap_or_default();
                        crate::history_jobs::add_screenshot(
                            frame.clone(),
                            Some((dest.clone(), bytes)),
                            name,
                            |_| {},
                        );
                    }
                    // The entry is still being written; it keeps Recap's copy.
                    None => {}
                }
                let msg = format!("Saved to {}", naming::contract_tilde(&dest));
                println!("{msg}");
                self.as_mut().sync();
                self.as_mut().toast(qs(&msg), qs("save"), qs("ok"));
            }
            Err(e) => {
                eprintln!("recap: could not save {}: {e}", dest.display());
                self.as_mut()
                    .toast(qs(&format!("Could not save: {e}")), qs("warn"), qs("error"));
            }
        }
    }

    fn dismiss(self: Pin<&mut Self>, id: i32) {
        let gone = controller::with(|c| c.quick_mut(|q| q.dismiss(card_id(id))));
        if let Some(card) = gone {
            discard_files(&[card]);
        }
        self.sync();
    }

    fn toggle_pin(mut self: Pin<&mut Self>, id: i32) {
        let pinned = controller::with(|c| c.quick_mut(|q| q.toggle_pin(card_id(id))));
        self.as_mut().sync();
        if let Some(p) = pinned {
            let msg = if p {
                "Kept — won’t auto-dismiss"
            } else {
                "Will auto-dismiss"
            };
            self.as_mut().toast(qs(msg), qs("pin"), qs("ok"));
        }
    }

    fn open(self: Pin<&mut Self>, id: i32, action: QString) {
        if action.to_string() == "trim" {
            let file = controller::with(|c| {
                c.quick()
                    .get(card_id(id))?
                    .capture
                    .path()
                    .map(Path::to_owned)
            });
            if let Some(p) = file {
                crate::bridge::windows::open_trimmer(p);
                return;
            }
        }
        if action.to_string() == "edit" {
            let card = controller::with(|c| c.quick().get(card_id(id)).cloned());
            if let Some(card) = card
                && let Capture::Image { frame, .. } = card.capture
            {
                crate::bridge::windows::open_editor(crate::bridge::windows::EditorInput {
                    frame,
                    name: card.name,
                });
                return;
            }
        }
        // Anything else (an action the card does not have) does nothing.
        eprintln!("recap: no {action} for this capture");
    }

    fn file_url(&self, id: i32) -> QString {
        let file = controller::with(|c| c.quick().get(card_id(id))?.file.clone());
        match file {
            Some(p) => qs(&file_url(&p)),
            None => QString::default(),
        }
    }
}

/// Put a file on the clipboard (recordings, GIFs) and say so.
fn copy_file(mut qa: Pin<&mut qobject::QuickAccess>, path: &Path) {
    native::set_clipboard_url(&qs(&file_url(path)));
    native::hold_clipboard();
    qa.as_mut()
        .toast(qs("Copied file to clipboard"), qs("copy"), qs("ok"));
}

/// `path`, or the next free `name (2).png` beside it.
fn unused_path(path: &Path) -> PathBuf {
    if !path.exists() {
        return path.to_owned();
    }
    let dir = path.parent().unwrap_or(Path::new("."));
    let stem = path
        .file_stem()
        .map(|s| s.to_string_lossy().into_owned())
        .unwrap_or_default();
    let ext = path
        .extension()
        .map(|s| s.to_string_lossy().into_owned())
        .unwrap_or_default();
    naming::unique_path(dir, &stem, &ext)
}
