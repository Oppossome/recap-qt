//! cxx-qt bridges. Bridges are thin: they convert units, forward to the logic crates and
//! emit signals (architecture §04 › recap-app).

pub mod annotation_canvas;
pub mod frozen_screen;
pub mod native;
pub mod overlay;
pub mod settings;
