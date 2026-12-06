//! The Quick access stack (FEATURES › 05): recent captures as cards, oldest first (the
//! newest sits nearest the screen corner).
//!
//! Pure data. The app owns one list in its controller; the UI mirrors it and handles the
//! auto-dismiss countdown, which pauses while a card is hovered or pinned.

use std::path::PathBuf;
use std::sync::Arc;
use std::time::{Duration, SystemTime};

use crate::capture::{Capture, format_bytes};
use crate::frame::Frame;
use crate::geometry::PxSize;

pub type CardId = u64;

/// Cards kept at once. When a new one arrives, the oldest unpinned card leaves.
pub const MAX_CARDS: usize = 5;
/// Thumbnail bounds: twice the card's 288 × 180 thumbnail, sharp on HiDPI.
pub const THUMB_SIZE: PxSize = PxSize::new(576, 360);

#[derive(Debug, Clone)]
pub struct Card {
    pub id: CardId,
    pub capture: Capture,
    /// File name shown on the card, e.g. `Screenshot 2026-12-04 14-32-07.png`.
    pub name: String,
    /// Where Save writes when the capture has no file yet.
    pub save_path: PathBuf,
    pub created: SystemTime,
    /// Kept: no auto-dismiss.
    pub pinned: bool,
    /// Encoded size, once known.
    pub bytes: Option<u64>,
    /// A file other apps can take (drag-out): the saved file, or a session copy.
    pub file: Option<PathBuf>,
    /// The session copy Recap wrote itself; deleted when the card leaves.
    pub temp_file: Option<PathBuf>,
    pub thumb: Option<Arc<Frame>>,
    /// The History entry made for this capture, once it is written.
    pub history_id: Option<crate::history::EntryId>,
}

impl Card {
    /// Saved to disk by the user (not just a session copy).
    pub fn is_saved(&self) -> bool {
        self.capture.path().is_some()
    }

    /// `W × H · size · time ago`; the size is left out until it is known.
    pub fn info(&self, now: SystemTime) -> String {
        let mut parts = vec![self.capture.size().label()];
        if let Some(b) = self.bytes {
            parts.push(format_bytes(b));
        }
        parts.push(time_ago(
            now.duration_since(self.created).unwrap_or_default(),
        ));
        parts.join(" · ")
    }
}

/// `just now`, `4 min ago`, `2 h ago`, `3 d ago`.
pub fn time_ago(d: Duration) -> String {
    let s = d.as_secs();
    match s {
        0..60 => "just now".into(),
        60..3600 => format!("{} min ago", s / 60),
        3600..86_400 => format!("{} h ago", s / 3600),
        _ => format!("{} d ago", s / 86_400),
    }
}

#[derive(Debug)]
pub struct QuickAccessList {
    cards: Vec<Card>,
    next_id: CardId,
    limit: usize,
}

impl Default for QuickAccessList {
    fn default() -> Self {
        Self::with_limit(MAX_CARDS)
    }
}

impl QuickAccessList {
    pub fn with_limit(limit: usize) -> Self {
        Self {
            cards: Vec::new(),
            next_id: 1,
            limit: limit.max(1),
        }
    }

    pub fn cards(&self) -> &[Card] {
        &self.cards
    }

    pub fn len(&self) -> usize {
        self.cards.len()
    }

    pub fn is_empty(&self) -> bool {
        self.cards.is_empty()
    }

    pub fn get(&self, id: CardId) -> Option<&Card> {
        self.cards.iter().find(|c| c.id == id)
    }

    pub fn get_mut(&mut self, id: CardId) -> Option<&mut Card> {
        self.cards.iter_mut().find(|c| c.id == id)
    }

    /// Add a card for `capture`. Returns its id and the cards pushed out to stay within the
    /// limit (oldest unpinned first), so the caller can clean up their files.
    pub fn add(
        &mut self,
        capture: Capture,
        name: String,
        save_path: PathBuf,
        created: SystemTime,
    ) -> (CardId, Vec<Card>) {
        let id = self.next_id;
        self.next_id += 1;
        let thumb = match &capture {
            Capture::Image { frame, .. } => Some(Arc::new(frame.thumbnail(THUMB_SIZE))),
            // Video thumbnails come from recap-media with recording.
            Capture::Video { .. } | Capture::Gif { .. } => None,
        };
        let file = capture.path().map(PathBuf::from);
        self.cards.push(Card {
            id,
            capture,
            name,
            save_path,
            created,
            pinned: false,
            bytes: None,
            file,
            temp_file: None,
            thumb,
            history_id: None,
        });
        let mut removed = Vec::new();
        while self.cards.len() > self.limit {
            let Some(i) = self.cards.iter().position(|c| !c.pinned && c.id != id) else {
                break;
            };
            removed.push(self.cards.remove(i));
        }
        (id, removed)
    }

    /// Remove a card (× or the countdown ran out).
    pub fn dismiss(&mut self, id: CardId) -> Option<Card> {
        let i = self.cards.iter().position(|c| c.id == id)?;
        Some(self.cards.remove(i))
    }

    /// Keep or release a card. Returns the new state.
    pub fn toggle_pin(&mut self, id: CardId) -> Option<bool> {
        let c = self.get_mut(id)?;
        c.pinned = !c.pinned;
        Some(c.pinned)
    }

    /// A file for drag-out is ready: a session copy Recap owns.
    pub fn set_temp_file(&mut self, id: CardId, path: PathBuf, bytes: u64) -> bool {
        let Some(c) = self.get_mut(id) else {
            return false;
        };
        c.bytes = Some(bytes);
        if c.file.is_none() {
            c.file = Some(path.clone());
        }
        c.temp_file = Some(path);
        true
    }

    /// The capture was saved to `path`: it becomes the card's file.
    pub fn mark_saved(&mut self, id: CardId, path: PathBuf, bytes: u64) -> bool {
        let Some(c) = self.get_mut(id) else {
            return false;
        };
        if let Capture::Image { path: p, .. } = &mut c.capture {
            *p = Some(path.clone());
        }
        c.file = Some(path);
        c.bytes = Some(bytes);
        true
    }

    /// The capture got its History entry.
    pub fn set_history_id(&mut self, id: CardId, entry: crate::history::EntryId) -> bool {
        let Some(c) = self.get_mut(id) else {
            return false;
        };
        c.history_id = Some(entry);
        true
    }

    /// Remove every card (the process is ending).
    pub fn clear(&mut self) -> Vec<Card> {
        std::mem::take(&mut self.cards)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn image() -> Capture {
        Capture::Image {
            path: None,
            frame: Arc::new(Frame::filled(PxSize::new(1200, 900), [9, 9, 9, 255])),
        }
    }

    fn add(l: &mut QuickAccessList, n: u32) -> (CardId, Vec<Card>) {
        l.add(
            image(),
            format!("Screenshot {n}.png"),
            format!("/tmp/Screenshot {n}.png").into(),
            SystemTime::UNIX_EPOCH,
        )
    }

    #[test]
    fn newest_last_and_ids_unique() {
        let mut l = QuickAccessList::default();
        let (a, _) = add(&mut l, 1);
        let (b, _) = add(&mut l, 2);
        assert_ne!(a, b);
        assert_eq!(l.cards().last().unwrap().id, b);
    }

    #[test]
    fn thumbnails_fit_the_card() {
        let mut l = QuickAccessList::default();
        let (id, _) = add(&mut l, 1);
        let t = l.get(id).unwrap().thumb.clone().unwrap().size();
        assert!(t.width <= THUMB_SIZE.width && t.height <= THUMB_SIZE.height);
        assert!(
            t.width == THUMB_SIZE.width || t.height == THUMB_SIZE.height,
            "as large as fits"
        );
        // The 1200 × 900 capture keeps its 4:3.
        assert_eq!(t.width * 3, t.height * 4);
    }

    #[test]
    fn limit_pushes_out_oldest_unpinned() {
        let mut l = QuickAccessList::with_limit(2);
        let (a, _) = add(&mut l, 1);
        let (b, _) = add(&mut l, 2);
        l.toggle_pin(a);
        let (c, removed) = add(&mut l, 3);
        assert_eq!(removed.iter().map(|c| c.id).collect::<Vec<_>>(), [b]);
        let ids: Vec<_> = l.cards().iter().map(|c| c.id).collect();
        assert_eq!(ids, [a, c]);
    }

    #[test]
    fn pinned_cards_can_exceed_the_limit() {
        let mut l = QuickAccessList::with_limit(1);
        let (a, _) = add(&mut l, 1);
        l.toggle_pin(a);
        let (_, removed) = add(&mut l, 2);
        assert!(removed.is_empty());
        assert_eq!(l.len(), 2);
    }

    #[test]
    fn dismiss_and_pin() {
        let mut l = QuickAccessList::default();
        let (a, _) = add(&mut l, 1);
        assert_eq!(l.toggle_pin(a), Some(true));
        assert_eq!(l.toggle_pin(a), Some(false));
        assert_eq!(l.dismiss(a).unwrap().id, a);
        assert!(l.dismiss(a).is_none());
        assert!(l.is_empty());
    }

    #[test]
    fn saving_makes_the_file_permanent() {
        let mut l = QuickAccessList::default();
        let (a, _) = add(&mut l, 1);
        l.set_temp_file(a, "/run/recap/x.png".into(), 2048);
        assert_eq!(
            l.get(a).unwrap().file.as_deref(),
            Some("/run/recap/x.png".as_ref())
        );
        assert!(!l.get(a).unwrap().is_saved());
        l.mark_saved(a, "/home/u/Pictures/x.png".into(), 2048);
        let c = l.get(a).unwrap();
        assert!(c.is_saved());
        assert_eq!(c.file.as_deref(), Some("/home/u/Pictures/x.png".as_ref()));
        // A late session copy does not replace the saved file.
        l.set_temp_file(a, "/run/recap/y.png".into(), 2048);
        assert_eq!(
            l.get(a).unwrap().file.as_deref(),
            Some("/home/u/Pictures/x.png".as_ref())
        );
    }

    #[test]
    fn info_line() {
        let mut l = QuickAccessList::default();
        let (a, _) = add(&mut l, 1);
        let later = SystemTime::UNIX_EPOCH + Duration::from_secs(250);
        assert_eq!(l.get(a).unwrap().info(later), "1200 × 900 · 4 min ago");
        l.set_temp_file(a, "/x".into(), 840 * 1024);
        assert_eq!(
            l.get(a).unwrap().info(later),
            "1200 × 900 · 840 KB · 4 min ago"
        );
    }

    #[test]
    fn ago_formats() {
        assert_eq!(time_ago(Duration::from_secs(5)), "just now");
        assert_eq!(time_ago(Duration::from_secs(7200)), "2 h ago");
        assert_eq!(time_ago(Duration::from_secs(200_000)), "2 d ago");
    }
}
