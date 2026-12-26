//! [`AppContext`]: the shared, read-mostly services every part of the app gets
//! (architecture §04 › recap-app).

use std::sync::{Arc, Mutex, OnceLock};
use std::time::Duration;

use recap_capture::CaptureBackend;
use recap_capture::window_list::WindowSource;
use recap_core::SettingsStore;
use recap_core::history::{HistoryLoad, HistoryStore};
use recap_core::settings::{LoadOutcome, Managed};

pub struct AppContext {
    pub settings: SettingsStore,
    pub history: Arc<HistoryStore>,
    pub capture: Arc<dyn CaptureBackend>,
    /// Where snapping gets the window list (architecture §04 › Window snapping); `None`
    /// on desktops without one, and with the test backend, which lists its own.
    pub windows: Option<Arc<dyn WindowSource>>,
    /// Portal calls and other async work (architecture §06: two workers).
    pub runtime: tokio::runtime::Runtime,
    /// A problem found at start-up that the first window shows as a toast (a broken
    /// settings file).
    pub startup_warning: Mutex<Option<String>>,
}

/// Settings writes are debounced (architecture §04 › Settings store).
const SETTINGS_DEBOUNCE: Duration = Duration::from_millis(300);

impl AppContext {
    /// Settings come from `$XDG_CONFIG_HOME/recap/settings.toml`; History is stored in
    /// `$XDG_DATA_HOME/recap/history`.
    pub fn new() -> Self {
        let runtime = tokio::runtime::Builder::new_multi_thread()
            .worker_threads(2)
            .thread_name("recap-rt")
            .enable_all()
            .build()
            .expect("tokio runtime");
        let capture = recap_capture::probe(runtime.handle().clone());
        let windows = if capture.lists_windows() {
            None
        } else {
            recap_capture::window_list::probe(runtime.handle().clone())
        };
        if std::env::var_os("RECAP_DEBUG").is_some() {
            let name = match &windows {
                Some(w) => w.name(),
                None if capture.lists_windows() => capture.name(),
                None => "none",
            };
            eprintln!("recap: window list for snapping: {name}");
        }
        let (history, load) = HistoryStore::open(recap_core::naming::history_dir());
        if let HistoryLoad::Broken { reason, backup } = load {
            match backup {
                Some(b) => eprintln!(
                    "recap: history could not be read ({reason}); starting empty, kept {}",
                    b.display()
                ),
                None => eprintln!(
                    "recap: history could not be read ({reason}); starting empty, and not \
                     saving it this session so the old index is not lost"
                ),
            }
        }
        // Settings fixed by the system configuration (NixOS / Home Manager `programs.recap.settings`).
        let (managed, managed_warning) =
            match Managed::load(&recap_core::naming::managed_settings_files()) {
                Ok(m) => (m, None),
                Err(e) => {
                    eprintln!("recap: managed settings ignored: {e}");
                    (
                        Managed::default(),
                        Some("Managed settings were invalid · ignored".to_owned()),
                    )
                }
            };
        let (settings, outcome) = SettingsStore::open_managed(
            recap_core::naming::settings_file(),
            managed,
            desktop_defaults(),
            SETTINGS_DEBOUNCE,
        );
        let settings_warning = match outcome {
            LoadOutcome::Broken {
                reason,
                backup: Some(backup),
            } => {
                eprintln!(
                    "recap: settings could not be read ({reason}); using defaults, kept {}",
                    backup.display()
                );
                Some("Settings file was broken · using defaults")
            }
            LoadOutcome::Broken {
                reason,
                backup: None,
            } => {
                eprintln!(
                    "recap: settings could not be read ({reason}) or copied aside; using \
                     defaults and leaving the file alone"
                );
                Some("Settings file was broken · changes won't be saved")
            }
            LoadOutcome::Loaded | LoadOutcome::Missing => None,
        };
        let warnings: Vec<&str> = [settings_warning, managed_warning.as_deref()]
            .into_iter()
            .flatten()
            .collect();
        let startup_warning = (!warnings.is_empty()).then(|| warnings.join("\n"));
        Self {
            settings,
            history: Arc::new(history),
            capture,
            windows,
            runtime,
            startup_warning: Mutex::new(startup_warning),
        }
    }

    pub fn history_limit(&self) -> usize {
        self.settings.get().history.limit as usize
    }

    /// Write anything still pending (settings) before the process ends.
    pub fn shutdown(&self) {
        if let Err(e) = self.settings.flush() {
            eprintln!("recap: could not write settings: {e}");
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

/// The desktop-dependent defaults for this session (see
/// [`recap_core::settings::DesktopDefaults`]). GNOME with Qt on Wayland has no layer shell,
/// so Recap cannot place Quick access; "Ubuntu on Xorg" and offscreen runs keep it. Windows
/// holds most of the Linux shortcuts itself.
fn desktop_defaults() -> recap_core::settings::DesktopDefaults {
    let gnome_wayland = recap_capture::session::desktop_is("GNOME")
        && recap_capture::qt_platform() == recap_capture::QtPlatform::Wayland;
    recap_core::settings::DesktopDefaults {
        quick_access: !gnome_wayland,
        windows_shortcuts: cfg!(windows),
    }
}
