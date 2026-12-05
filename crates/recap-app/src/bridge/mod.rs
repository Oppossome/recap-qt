//! cxx-qt bridges. Bridges are thin: they convert units, forward to the logic crates and
//! emit signals (architecture §04 › recap-app).

pub mod annotation_canvas;
pub mod capture_thumb;
pub mod daemon;
pub mod editor_session;
pub mod frozen_screen;
pub mod gifs;
pub mod history;
pub mod loupe;
pub mod native;
pub mod overlay;
pub mod quick_access;
pub mod settings;
pub mod trimmer;
pub mod windows;
