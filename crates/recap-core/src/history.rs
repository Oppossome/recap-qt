//! History of past captures (FEATURES › 08) and the [`HistoryStore`] that owns it
//! (architecture §04 › History store).
//!
//! One store, shared by everything that finishes a capture. On disk:
//!
//! ```text
//! $XDG_DATA_HOME/recap/history/
//!   history.json        index, newest first, with a version field
//!   thumbs/<id>.png     one small thumbnail per entry, made once when it is added
//!   files/<name>        Recap's own copies of captures that were only copied
//! ```
//!
//! Files are only ever deleted when Recap owns them (`owned`); removing or pruning an entry
//! of a saved file deletes the entry and its thumbnail, never the file. Every change is
//! written straight away (atomically): changes are rare, and Recap may exit right after one.

use crate::sync::MutexExt;
use std::path::{Path, PathBuf};
use std::sync::Mutex;
use std::time::{Duration, SystemTime};

use jiff::tz::TimeZone;
use jiff::{Timestamp, ZonedDateTime};
use serde::{Deserialize, Serialize};
use tokio::sync::watch;

use crate::capture::{CaptureKind, format_bytes};
use crate::frame::Frame;
use crate::fsutil;
use crate::geometry::PxSize;
use crate::naming;

/// Bumped when the on-disk format changes incompatibly.
pub const HISTORY_VERSION: u32 = 1;
/// Thumbnail bounds: twice a History card's thumbnail, sharp on HiDPI.
pub const THUMB_SIZE: PxSize = PxSize::new(512, 320);

pub type EntryId = u64;

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct HistoryEntry {
    pub id: EntryId,
    pub kind: CaptureKind,
    /// The saved file, or Recap's own copy (`owned`).
    pub path: PathBuf,
    /// The file lives in the history folder and is deleted with the entry (captures that
    /// were only copied).
    pub owned: bool,
    pub size: PxSize,
    pub bytes: u64,
    #[serde(default)]
    pub duration: Option<Duration>,
    #[serde(with = "epoch_ms")]
    pub created: SystemTime,
    #[serde(default)]
    pub pinned: bool,
    /// Small PNG in `thumbs/`; `None` if it could not be made.
    #[serde(default)]
    pub thumb: Option<PathBuf>,
}

impl HistoryEntry {
    /// File name shown on the card.
    pub fn name(&self) -> String {
        self.path
            .file_name()
            .map(|n| n.to_string_lossy().into_owned())
            .unwrap_or_default()
    }

    /// `W × H · size · time`, plus `· copied only` for captures that were never saved.
    pub fn info(&self, now: SystemTime, tz: &TimeZone) -> String {
        let mut s = format!(
            "{} · {} · {}",
            self.size.label(),
            format_bytes(self.bytes),
            time_label(self.created, now, tz)
        );
        if self.owned {
            s.push_str(" · copied only");
        }
        s
    }

    /// The thumbnail badge, as on Quick access cards.
    pub fn badge(&self) -> String {
        crate::capture::badge(
            self.kind,
            Some(&self.path),
            self.duration.unwrap_or_default(),
        )
    }
}

/// What a new entry is made of; the store assigns the id.
#[derive(Debug, Clone)]
pub struct NewEntry {
    pub kind: CaptureKind,
    pub path: PathBuf,
    pub owned: bool,
    pub size: PxSize,
    pub bytes: u64,
    pub duration: Option<Duration>,
    pub created: SystemTime,
}

/// The day groups History shows, newest first.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord)]
pub enum DayGroup {
    Today,
    Yesterday,
    Earlier,
}

impl DayGroup {
    pub fn title(self) -> &'static str {
        match self {
            DayGroup::Today => "Today",
            DayGroup::Yesterday => "Yesterday",
            DayGroup::Earlier => "Earlier",
        }
    }
}

fn zoned(t: SystemTime, tz: &TimeZone) -> Option<ZonedDateTime> {
    Some(Timestamp::try_from(t).ok()?.to_zoned_datetime(tz.clone()))
}

/// Which group `created` falls in, by calendar day in `tz`.
pub fn day_group(created: SystemTime, now: SystemTime, tz: &TimeZone) -> DayGroup {
    let (Some(c), Some(n)) = (zoned(created, tz), zoned(now, tz)) else {
        return DayGroup::Earlier;
    };
    let (cd, nd) = (c.date(), n.date());
    if cd >= nd {
        DayGroup::Today
    } else if nd.yesterday().is_ok_and(|y| y == cd) {
        DayGroup::Yesterday
    } else {
        DayGroup::Earlier
    }
}

/// `14:32` today and yesterday, `Sat 15:40` earlier.
pub fn time_label(created: SystemTime, now: SystemTime, tz: &TimeZone) -> String {
    let Some(c) = zoned(created, tz) else {
        return String::new();
    };
    match day_group(created, now, tz) {
        DayGroup::Today | DayGroup::Yesterday => c.strftime("%H:%M").to_string(),
        DayGroup::Earlier => c.strftime("%a %H:%M").to_string(),
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum HistoryLoad {
    Loaded,
    Missing,
    /// Unreadable: starts empty, the broken index was moved to `backup`. When that failed
    /// (`None`) the index is left as it is and not written this session.
    Broken {
        reason: String,
        backup: Option<PathBuf>,
    },
}

#[derive(Debug, Serialize, Deserialize)]
struct Index {
    version: u32,
    next_id: EntryId,
    /// Newest first.
    entries: Vec<HistoryEntry>,
}

struct Inner {
    entries: Vec<HistoryEntry>,
    next_id: EntryId,
}

/// The single owner of the history (architecture §04 › History store). Thread-safe:
/// captures are added from worker threads.
pub struct HistoryStore {
    inner: Mutex<Inner>,
    /// `None`: in memory only (tests, or when the folder cannot be used).
    dir: Option<PathBuf>,
    /// False when a broken index could not be moved aside: writing would lose it.
    write_index: bool,
    /// Bumped on every change.
    rev: watch::Sender<u64>,
}

impl HistoryStore {
    pub fn in_memory() -> Self {
        Self::with(None, Vec::new(), 1)
    }

    fn with(dir: Option<PathBuf>, entries: Vec<HistoryEntry>, next_id: EntryId) -> Self {
        let (rev, _) = watch::channel(0);
        Self {
            inner: Mutex::new(Inner { entries, next_id }),
            dir,
            write_index: true,
            rev,
        }
    }

    /// Load `dir/history.json` (see [`HistoryLoad`]); later changes are written back.
    pub fn open(dir: impl Into<PathBuf>) -> (Self, HistoryLoad) {
        let dir = dir.into();
        let index = dir.join("history.json");
        let (entries, next_id, outcome) = match std::fs::read(&index) {
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
                (Vec::new(), 1, HistoryLoad::Missing)
            }
            Err(e) => (Vec::new(), 1, broken(&index, e.to_string())),
            Ok(bytes) => match serde_json::from_slice::<Index>(&bytes) {
                Ok(i) if i.version == HISTORY_VERSION => {
                    let next = i
                        .entries
                        .iter()
                        .map(|e| e.id + 1)
                        .max()
                        .unwrap_or(1)
                        .max(i.next_id);
                    (i.entries, next, HistoryLoad::Loaded)
                }
                Ok(i) => (
                    Vec::new(),
                    1,
                    broken(&index, format!("unknown version {}", i.version)),
                ),
                Err(e) => (Vec::new(), 1, broken(&index, e.to_string())),
            },
        };
        let mut store = Self::with(Some(dir), entries, next_id);
        store.write_index = !matches!(outcome, HistoryLoad::Broken { backup: None, .. });
        (store, outcome)
    }

    pub fn dir(&self) -> Option<&Path> {
        self.dir.as_deref()
    }

    /// Newest first.
    pub fn entries(&self) -> Vec<HistoryEntry> {
        self.lock().entries.clone()
    }

    pub fn len(&self) -> usize {
        self.lock().entries.len()
    }

    pub fn is_empty(&self) -> bool {
        self.len() == 0
    }

    pub fn get(&self, id: EntryId) -> Option<HistoryEntry> {
        self.lock().entries.iter().find(|e| e.id == id).cloned()
    }

    pub fn subscribe(&self) -> watch::Receiver<u64> {
        self.rev.subscribe()
    }

    fn lock(&self) -> std::sync::MutexGuard<'_, Inner> {
        self.inner.locked()
    }

    /// Add an entry at the top, then prune to `limit`. Returns its id and the entries
    /// pruned (their owned files and thumbnails are already deleted).
    pub fn add(&self, entry: NewEntry, limit: usize) -> (EntryId, Vec<HistoryEntry>) {
        let (id, removed) = {
            let mut g = self.lock();
            let id = g.next_id;
            g.next_id += 1;
            g.entries.insert(
                0,
                HistoryEntry {
                    id,
                    kind: entry.kind,
                    path: entry.path,
                    owned: entry.owned,
                    size: entry.size,
                    bytes: entry.bytes,
                    duration: entry.duration,
                    created: entry.created,
                    pinned: false,
                    thumb: None,
                },
            );
            let removed = prune(&mut g.entries, limit, Some(id));
            (id, removed)
        };
        self.changed(&removed);
        (id, removed)
    }

    /// A screenshot finished. Writes its thumbnail and, for captures that were only
    /// copied, Recap's own copy of the PNG. Blocking (encodes PNGs): call off the GUI
    /// thread. `saved` is the file the user saved, if any.
    pub fn add_image(
        &self,
        frame: &Frame,
        saved: Option<(&Path, u64)>,
        name: &str,
        created: SystemTime,
        limit: usize,
    ) -> std::io::Result<(EntryId, Vec<HistoryEntry>)> {
        let (path, owned, bytes) = match saved {
            Some((p, bytes)) => (p.to_owned(), false, bytes),
            None => {
                let dir = self.require_dir()?.join("files");
                let (stem, ext) = split_name(name);
                let path = naming::unique_path(&dir, &stem, &ext);
                let png = frame.to_png().map_err(std::io::Error::other)?;
                fsutil::write_atomic(&path, &png)?;
                (path, true, png.len() as u64)
            }
        };
        let (id, removed) = self.add(
            NewEntry {
                kind: CaptureKind::Screenshot,
                path,
                owned,
                size: frame.size(),
                bytes,
                duration: None,
                created,
            },
            limit,
        );
        if self.dir.is_some()
            && let Err(e) = self.write_thumb(id, frame)
        {
            eprintln!("recap: could not make a history thumbnail: {e}");
        }
        Ok((id, removed))
    }

    /// Add a recording or GIF in the user's folder, with its thumbnail. Blocking: call off
    /// the GUI thread. Recap never owns such a file, whatever `entry.owned` says, so it is
    /// never deleted with the entry.
    pub fn add_media(
        &self,
        entry: NewEntry,
        thumb: Option<&Frame>,
        limit: usize,
    ) -> (EntryId, Vec<HistoryEntry>) {
        let (id, removed) = self.add(
            NewEntry {
                owned: false,
                ..entry
            },
            limit,
        );
        if let (true, Some(frame)) = (self.dir.is_some(), thumb)
            && let Err(e) = self.write_thumb(id, frame)
        {
            eprintln!("recap: could not make a history thumbnail: {e}");
        }
        (id, removed)
    }

    fn require_dir(&self) -> std::io::Result<&Path> {
        self.dir
            .as_deref()
            .ok_or_else(|| std::io::Error::other("history is not stored on disk"))
    }

    fn write_thumb(&self, id: EntryId, frame: &Frame) -> std::io::Result<()> {
        let path = self.require_dir()?.join("thumbs").join(format!("{id}.png"));
        let png = frame
            .thumbnail(THUMB_SIZE)
            .to_png()
            .map_err(std::io::Error::other)?;
        fsutil::write_atomic(&path, &png)?;
        let found = {
            let mut g = self.lock();
            match g.entries.iter_mut().find(|e| e.id == id) {
                Some(e) => {
                    e.thumb = Some(path.clone());
                    true
                }
                None => false,
            }
        };
        if found {
            self.changed(&[]);
        } else {
            // Pruned meanwhile.
            let _ = std::fs::remove_file(&path);
        }
        Ok(())
    }

    /// The history size setting changed: prune at once. Returns what was removed.
    pub fn set_limit(&self, limit: usize) -> Vec<HistoryEntry> {
        let removed = prune(&mut self.lock().entries, limit, None);
        if !removed.is_empty() {
            self.changed(&removed);
        }
        removed
    }

    /// Pin (always kept) or unpin. Unpinning prunes to `limit` again. Returns the new
    /// state and anything pruned.
    pub fn toggle_pin(&self, id: EntryId, limit: usize) -> Option<(bool, Vec<HistoryEntry>)> {
        let (pinned, removed) = {
            let mut g = self.lock();
            let e = g.entries.iter_mut().find(|e| e.id == id)?;
            e.pinned = !e.pinned;
            let pinned = e.pinned;
            let removed = if pinned {
                Vec::new()
            } else {
                prune(&mut g.entries, limit, None)
            };
            (pinned, removed)
        };
        self.changed(&removed);
        Some((pinned, removed))
    }

    /// Remove an entry. Saved files are kept; Recap's own copies go with it.
    pub fn remove(&self, id: EntryId) -> Option<HistoryEntry> {
        let removed = {
            let mut g = self.lock();
            let i = g.entries.iter().position(|e| e.id == id)?;
            g.entries.remove(i)
        };
        self.changed(std::slice::from_ref(&removed));
        Some(removed)
    }

    /// Remove every entry, pinned ones included. Returns how many there were.
    pub fn clear(&self) -> usize {
        let removed = std::mem::take(&mut self.lock().entries);
        let n = removed.len();
        self.changed(&removed);
        n
    }

    /// A copied-only capture was saved to `path`: the entry now points there, and Recap's
    /// own copy is deleted.
    pub fn mark_saved(&self, id: EntryId, path: PathBuf, bytes: u64) -> bool {
        let old = {
            let mut g = self.lock();
            let Some(e) = g.entries.iter_mut().find(|e| e.id == id) else {
                return false;
            };
            let old = e.owned.then(|| e.path.clone());
            e.path = path;
            e.owned = false;
            e.bytes = bytes;
            old
        };
        if let Some(old) = old {
            let _ = std::fs::remove_file(old);
        }
        self.changed(&[]);
        true
    }

    /// Delete what `removed` owned, write the index, tell subscribers.
    fn changed(&self, removed: &[HistoryEntry]) {
        for e in removed {
            if e.owned {
                let _ = std::fs::remove_file(&e.path);
            }
            if let Some(t) = &e.thumb {
                let _ = std::fs::remove_file(t);
            }
        }
        if let (Some(dir), true) = (&self.dir, self.write_index) {
            let index = {
                let g = self.lock();
                Index {
                    version: HISTORY_VERSION,
                    next_id: g.next_id,
                    entries: g.entries.clone(),
                }
            };
            let written = serde_json::to_vec_pretty(&index)
                .map_err(std::io::Error::other)
                .and_then(|json| fsutil::write_atomic(&dir.join("history.json"), &json));
            if let Err(e) = written {
                eprintln!("recap: could not write the history index: {e}");
            }
        }
        self.rev.send_modify(|r| *r = r.wrapping_add(1));
    }
}

/// Oldest unpinned entries go first until `entries` fits `limit`. `keep` is never removed
/// (the entry just added).
fn prune(
    entries: &mut Vec<HistoryEntry>,
    limit: usize,
    keep: Option<EntryId>,
) -> Vec<HistoryEntry> {
    let mut removed = Vec::new();
    while entries.len() > limit {
        let Some(i) = entries
            .iter()
            .rposition(|e| !e.pinned && Some(e.id) != keep)
        else {
            break;
        };
        removed.push(entries.remove(i));
    }
    removed
}

fn broken(index: &Path, reason: String) -> HistoryLoad {
    let backup = index.with_extension("json.bak");
    let backup = match std::fs::rename(index, &backup) {
        Ok(()) => Some(backup),
        Err(e) => {
            eprintln!("recap: could not move {} aside: {e}", index.display());
            None
        }
    };
    HistoryLoad::Broken { reason, backup }
}

fn split_name(name: &str) -> (String, String) {
    let p = Path::new(name);
    let stem = p
        .file_stem()
        .map(|s| s.to_string_lossy().into_owned())
        .unwrap_or_else(|| "Capture".into());
    let ext = p
        .extension()
        .map(|s| s.to_string_lossy().into_owned())
        .unwrap_or_else(|| "png".into());
    (stem, ext)
}

/// `SystemTime` as milliseconds since the Unix epoch.
mod epoch_ms {
    use std::time::{Duration, SystemTime, UNIX_EPOCH};

    use serde::{Deserialize, Deserializer, Serializer};

    pub fn serialize<S: Serializer>(t: &SystemTime, s: S) -> Result<S::Ok, S::Error> {
        let ms = t.duration_since(UNIX_EPOCH).unwrap_or_default().as_millis();
        s.serialize_u64(ms as u64)
    }

    pub fn deserialize<'de, D: Deserializer<'de>>(d: D) -> Result<SystemTime, D::Error> {
        Ok(UNIX_EPOCH + Duration::from_millis(u64::deserialize(d)?))
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::time::UNIX_EPOCH;

    fn entry(n: u64) -> NewEntry {
        NewEntry {
            kind: CaptureKind::Screenshot,
            path: format!("/pics/{n}.png").into(),
            owned: false,
            size: PxSize::new(10, 10),
            bytes: 100,
            duration: None,
            created: UNIX_EPOCH + Duration::from_secs(n),
        }
    }

    fn ids(s: &HistoryStore) -> Vec<EntryId> {
        s.entries().iter().map(|e| e.id).collect()
    }

    #[test]
    fn newest_first() {
        let s = HistoryStore::in_memory();
        let (a, _) = s.add(entry(1), 50);
        let (b, _) = s.add(entry(2), 50);
        assert_eq!(ids(&s), [b, a]);
    }

    #[test]
    fn prunes_oldest_unpinned_first() {
        let s = HistoryStore::in_memory();
        let (a, _) = s.add(entry(1), 3);
        let (b, _) = s.add(entry(2), 3);
        let (c, _) = s.add(entry(3), 3);
        s.toggle_pin(a, 3);
        let (d, removed) = s.add(entry(4), 3);
        assert_eq!(removed.iter().map(|e| e.id).collect::<Vec<_>>(), [b]);
        assert_eq!(ids(&s), [d, c, a]);
    }

    #[test]
    fn pinned_entries_are_never_pruned() {
        let s = HistoryStore::in_memory();
        let (a, _) = s.add(entry(1), 1);
        s.toggle_pin(a, 1);
        let (b, removed) = s.add(entry(2), 1);
        assert!(
            removed.is_empty(),
            "the new one and the pinned one both stay"
        );
        assert_eq!(ids(&s), [b, a]);
        // Unpinning brings the limit back into force.
        let (_, removed) = s.toggle_pin(a, 1).unwrap();
        assert_eq!(removed.iter().map(|e| e.id).collect::<Vec<_>>(), [a]);
    }

    #[test]
    fn lowering_the_limit_prunes_at_once() {
        let s = HistoryStore::in_memory();
        for n in 0..5 {
            s.add(entry(n), 50);
        }
        assert_eq!(s.set_limit(2).len(), 3);
        assert_eq!(s.len(), 2);
        assert!(s.set_limit(10).is_empty());
    }

    #[test]
    fn clear_removes_pinned_too() {
        let s = HistoryStore::in_memory();
        let (a, _) = s.add(entry(1), 50);
        s.toggle_pin(a, 50);
        s.add(entry(2), 50);
        assert_eq!(s.clear(), 2);
        assert!(s.is_empty());
    }

    #[test]
    fn changes_are_announced() {
        let s = HistoryStore::in_memory();
        let mut rx = s.subscribe();
        s.add(entry(1), 50);
        assert!(rx.has_changed().unwrap());
        rx.borrow_and_update();
        assert!(!rx.has_changed().unwrap());
    }

    #[test]
    fn round_trip_and_owned_files() {
        let dir = tempfile::tempdir().unwrap();
        let hist = dir.path().join("history");
        let (s, outcome) = HistoryStore::open(&hist);
        assert_eq!(outcome, HistoryLoad::Missing);
        let frame = Frame::filled(PxSize::new(1000, 500), [1, 2, 3, 255]);

        // Copied only: Recap keeps its own copy and a thumbnail.
        let (a, _) = s
            .add_image(&frame, None, "Shot.png", UNIX_EPOCH, 50)
            .unwrap();
        let ea = s.get(a).unwrap();
        assert!(ea.owned);
        assert_eq!(ea.path, hist.join("files/Shot.png"));
        assert!(ea.path.exists());
        let thumb = ea.thumb.clone().unwrap();
        let t = Frame::from_png(&std::fs::read(&thumb).unwrap()).unwrap();
        assert_eq!(t.size(), PxSize::new(512, 256));

        // Saved: the user's file is referenced, not copied.
        let saved = dir.path().join("Saved.png");
        std::fs::write(&saved, b"png").unwrap();
        let (b, _) = s
            .add_image(&frame, Some((&saved, 3)), "Saved.png", UNIX_EPOCH, 50)
            .unwrap();
        assert!(!s.get(b).unwrap().owned);

        // Reload from disk.
        let (s2, outcome) = HistoryStore::open(&hist);
        assert_eq!(outcome, HistoryLoad::Loaded);
        assert_eq!(s2.entries(), s.entries());
        let (c, _) = s2.add(entry(9), 50);
        assert!(c > b, "ids continue after a reload");

        // Removing deletes owned copies and thumbnails, never the user's file.
        s2.remove(a);
        assert!(!ea.path.exists());
        assert!(!thumb.exists());
        s2.remove(b);
        assert!(saved.exists());
    }

    #[test]
    fn media_is_never_owned() {
        let dir = tempfile::tempdir().unwrap();
        let (s, _) = HistoryStore::open(dir.path().join("h"));
        let file = dir.path().join("Recording.mp4");
        std::fs::write(&file, b"mp4").unwrap();
        let new = NewEntry {
            kind: CaptureKind::Recording,
            path: file.clone(),
            owned: true,
            ..entry(1)
        };
        let (a, _) = s.add_media(new, None, 50);
        assert!(!s.get(a).unwrap().owned);
        s.remove(a);
        assert!(file.exists(), "the user's file is kept");
    }

    #[test]
    fn saving_a_copied_capture_drops_the_copy() {
        let dir = tempfile::tempdir().unwrap();
        let (s, _) = HistoryStore::open(dir.path().join("h"));
        let frame = Frame::filled(PxSize::new(4, 4), [0; 4]);
        let (a, _) = s.add_image(&frame, None, "A.png", UNIX_EPOCH, 50).unwrap();
        let copy = s.get(a).unwrap().path;
        let saved = dir.path().join("A.png");
        assert!(s.mark_saved(a, saved.clone(), 10));
        let e = s.get(a).unwrap();
        assert_eq!(e.path, saved);
        assert!(!e.owned);
        assert!(!copy.exists());
    }

    #[test]
    fn broken_index_is_kept_aside() {
        let dir = tempfile::tempdir().unwrap();
        std::fs::write(dir.path().join("history.json"), b"{ nope").unwrap();
        let (s, outcome) = HistoryStore::open(dir.path());
        assert!(s.is_empty());
        let HistoryLoad::Broken {
            backup: Some(backup),
            ..
        } = outcome
        else {
            panic!("expected Broken with a backup")
        };
        assert!(backup.exists());
    }

    #[test]
    fn broken_index_that_cannot_be_moved_is_left_alone() {
        let dir = tempfile::tempdir().unwrap();
        let index = dir.path().join("history.json");
        std::fs::write(&index, b"{ nope").unwrap();
        // A non-empty folder where the backup goes: the rename fails.
        std::fs::create_dir_all(dir.path().join("history.json.bak/x")).unwrap();
        let (s, outcome) = HistoryStore::open(dir.path());
        assert!(matches!(outcome, HistoryLoad::Broken { backup: None, .. }));
        s.add(entry(1), 50);
        assert_eq!(s.len(), 1, "works in memory");
        assert_eq!(std::fs::read(&index).unwrap(), b"{ nope", "not overwritten");
    }

    #[test]
    fn grouping_and_labels() {
        let tz = TimeZone::UTC;
        let day = 86_400;
        // 2026-12-04 14:32:00 UTC.
        let now = UNIX_EPOCH + Duration::from_secs(1_796_394_720);
        let at = |secs_before: u64| now - Duration::from_secs(secs_before);
        assert_eq!(day_group(at(60), now, &tz), DayGroup::Today);
        assert_eq!(day_group(at(15 * 3600), now, &tz), DayGroup::Yesterday);
        assert_eq!(day_group(at(3 * day), now, &tz), DayGroup::Earlier);
        assert_eq!(time_label(at(0), now, &tz), "14:32");
        assert_eq!(time_label(at(3 * day), now, &tz), "Tue 14:32");
    }

    #[test]
    fn info_marks_copied_only() {
        let tz = TimeZone::UTC;
        let s = HistoryStore::in_memory();
        let mut e = entry(0);
        e.owned = true;
        e.bytes = 2048;
        let (id, _) = s.add(e, 50);
        let info = s.get(id).unwrap().info(UNIX_EPOCH, &tz);
        assert_eq!(info, "10 × 10 · 2 KB · 00:00 · copied only");
    }
}
