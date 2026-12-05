//! Pinned images (FEATURES › 02 › Pin to screen): the frames of the open pinned windows,
//! by id. The `PinnedWindow` QML draws one through `CaptureThumb { source: "pin:<id>" }`.

use std::collections::BTreeMap;
use std::sync::{Arc, Mutex};

use recap_core::Frame;

/// One pinned image: where it opens (logical px, relative to its screen) and what it shows.
#[derive(Clone)]
pub struct Pin {
    pub frame: Arc<Frame>,
    pub screen: usize,
    pub x: f64,
    pub y: f64,
    pub width: f64,
    pub height: f64,
}

struct Pins {
    next: i32,
    open: BTreeMap<i32, Pin>,
}

static PINS: Mutex<Pins> = Mutex::new(Pins {
    next: 1,
    open: BTreeMap::new(),
});

fn pins() -> std::sync::MutexGuard<'static, Pins> {
    PINS.lock().unwrap_or_else(|e| e.into_inner())
}

/// Keep `pin` until its window closes; returns its id.
pub fn add(pin: Pin) -> i32 {
    let mut p = pins();
    let id = p.next;
    p.next += 1;
    p.open.insert(id, pin);
    id
}

pub fn get(id: i32) -> Option<Pin> {
    pins().open.get(&id).cloned()
}

/// The window closed: forget the image.
pub fn remove(id: i32) {
    pins().open.remove(&id);
}

pub fn count() -> usize {
    pins().open.len()
}
