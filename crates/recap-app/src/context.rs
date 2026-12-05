//! [`AppContext`]: the shared, read-mostly services every part of the app gets
//! (architecture §04 › recap-app).

use std::sync::{Arc, OnceLock};

use recap_capture::CaptureBackend;
use recap_core::SettingsStore;
use recap_core::history::{HistoryLoad, HistoryStore};

pub struct AppContext {
    pub settings: SettingsStore,
    pub history: Arc<HistoryStore>,
    pub capture: Arc<dyn CaptureBackend>,
    /// Portal calls and other async work (architecture §06: two workers).
    pub runtime: tokio::runtime::Runtime,
}

impl AppContext {
    /// Settings still live in memory with defaults; persistence comes with the Settings
    /// milestone. History is stored in `$XDG_DATA_HOME/recap/history`.
    pub fn new() -> Self {
        let runtime = tokio::runtime::Builder::new_multi_thread()
            .worker_threads(2)
            .thread_name("recap-rt")
            .enable_all()
            .build()
            .expect("tokio runtime");
        let capture = recap_capture::probe(runtime.handle().clone());
        let (history, load) = HistoryStore::open(recap_core::naming::history_dir());
        if let HistoryLoad::Broken { reason, backup } = load {
            eprintln!(
                "recap: history could not be read ({reason}); starting empty, kept {}",
                backup.display()
            );
        }
        Self {
            settings: SettingsStore::in_memory(),
            history: Arc::new(history),
            capture,
            runtime,
        }
    }

    /// History size from Settings.
    pub fn history_limit(&self) -> usize {
        self.settings.get().history.limit as usize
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
