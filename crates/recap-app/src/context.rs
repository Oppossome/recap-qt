//! [`AppContext`]: the shared, read-mostly services every part of the app gets
//! (architecture §04 › recap-app).

use std::sync::{Arc, OnceLock};

use recap_core::SettingsStore;

pub struct AppContext {
    pub settings: SettingsStore,
}

impl AppContext {
    /// Milestone 1: settings live in memory with defaults; persistence comes with the
    /// Settings milestone.
    pub fn new() -> Self {
        Self {
            settings: SettingsStore::in_memory(),
        }
    }
}

static CONTEXT: OnceLock<Arc<AppContext>> = OnceLock::new();

/// Install the context. Must happen before QML is loaded.
pub fn install(ctx: AppContext) -> Arc<AppContext> {
    let ctx = Arc::new(ctx);
    if CONTEXT.set(ctx.clone()).is_err() {
        panic!("AppContext installed twice");
    }
    ctx
}

/// The installed context. QML singletons are created by the engine with no arguments,
/// so they reach shared services through here.
pub fn get() -> &'static Arc<AppContext> {
    CONTEXT.get().expect("AppContext not installed")
}
