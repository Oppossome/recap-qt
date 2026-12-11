//! System audio and microphone capture on Windows. Not there yet: WASAPI comes with
//! milestone 5 (docs/03-windows §11), and until then recordings get silent tracks.

use std::sync::Arc;

use super::Ring;

/// A running capture. Dropping it stops capturing.
pub struct Capture;

pub fn start(
    _system: Option<Arc<Ring>>,
    _mic: Option<Arc<Ring>>,
    _mic_device: Option<String>,
) -> Option<Capture> {
    eprintln!("recap: audio is not captured on Windows yet; recording silence");
    None
}
