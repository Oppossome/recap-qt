//! The store: the one owner of the settings, its subscribers and the file on disk.

use super::*;

/// What happened while loading settings from disk.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum LoadOutcome {
    /// File read and valid.
    Loaded,
    /// No file yet: defaults.
    Missing,
    /// File unreadable or invalid: defaults are used. The broken file was copied to `backup`;
    /// when that failed (`None`) nothing is written back, so the file is never lost.
    Broken {
        reason: String,
        backup: Option<PathBuf>,
    },
}

/// The single owner of the settings (architecture §04 › Settings store).
pub struct SettingsStore {
    tx: watch::Sender<Arc<Settings>>,
    /// What Reset and missing fields go back to (see [`DesktopDefaults`]).
    defaults: Arc<Settings>,
    /// Serialises `update`/`reset` so read-modify-write cannot interleave.
    write_lock: Mutex<()>,
    persist: Option<Persister>,
    disk: DiskView,
}

/// Turns the settings in effect into what `settings.toml` holds: the user's own values
/// where managed ones are in effect.
#[derive(Clone, Default)]
struct DiskView {
    managed: Arc<Managed>,
    /// The user's values for the managed settings (as loaded, then reset with the rest).
    user: Arc<Mutex<Settings>>,
}

impl DiskView {
    fn of(&self, effective: &Settings) -> Settings {
        let user = self.user.locked();
        self.managed.restore(effective, &user)
    }
}

impl SettingsStore {
    /// An in-memory store with defaults; nothing is written to disk.
    pub fn in_memory() -> Self {
        Self::with_settings(Settings::default())
    }

    pub fn with_settings(settings: Settings) -> Self {
        let (tx, _) = watch::channel(Arc::new(settings));
        Self {
            tx,
            defaults: Arc::new(Settings::default()),
            write_lock: Mutex::new(()),
            persist: None,
            disk: DiskView::default(),
        }
    }

    /// Load `path` (see [`LoadOutcome`]) and write every later change back to it,
    /// debounced by `debounce` (architecture: ~300 ms).
    pub fn open(path: impl Into<PathBuf>, debounce: Duration) -> (Self, LoadOutcome) {
        Self::open_managed(
            path,
            Managed::default(),
            DesktopDefaults::default(),
            debounce,
        )
    }

    /// [`open`](Self::open) with `managed` settings in effect over the file's, and the
    /// `desktop`'s defaults.
    pub fn open_managed(
        path: impl Into<PathBuf>,
        managed: Managed,
        desktop: DesktopDefaults,
        debounce: Duration,
    ) -> (Self, LoadOutcome) {
        let path = path.into();
        let defaults = desktop.settings();
        let (user, outcome) = load_file(&path, &defaults);
        // Both layers are valid on their own, every rule but shortcut uniqueness is per
        // setting, and `apply` clears clashing shortcuts: the result is valid too.
        let effective = managed.apply(&user);
        debug_assert_eq!(effective.validate(), Ok(()));
        let mut store = Self::with_settings(effective);
        store.defaults = Arc::new(defaults);
        store.disk = DiskView {
            managed: Arc::new(managed),
            user: Arc::new(Mutex::new(user)),
        };
        // A broken file that could not be copied aside stays as it is: changes this session
        // are kept in memory only.
        let lost_if_written = matches!(outcome, LoadOutcome::Broken { backup: None, .. });
        if !lost_if_written {
            let saved = store.get();
            store.persist = Some(Persister::spawn(
                path,
                debounce,
                store.tx.subscribe(),
                saved,
                store.disk.clone(),
            ));
        }
        (store, outcome)
    }

    /// The settings the system configuration fixes (empty when none).
    pub fn managed(&self) -> &Managed {
        &self.disk.managed
    }

    /// A cheap snapshot.
    pub fn get(&self) -> Arc<Settings> {
        self.tx.borrow().clone()
    }

    /// Change settings: `f` edits a copy, which is validated and then committed.
    /// On error nothing changes. Returns whether anything actually changed. Managed
    /// settings keep their values whatever `f` does.
    pub fn update(&self, f: impl FnOnce(&mut Settings)) -> Result<bool, Invalid> {
        self.try_update(|s| {
            f(s);
            Ok(())
        })
    }

    /// [`update`](Self::update) where `f` may refuse the change.
    fn try_update(
        &self,
        f: impl FnOnce(&mut Settings) -> Result<(), Invalid>,
    ) -> Result<bool, Invalid> {
        let _guard = self.write_lock.locked();
        let mut next = (*self.get()).clone();
        f(&mut next)?;
        next.version = SETTINGS_VERSION;
        let next = self.disk.managed.apply(&next);
        next.validate()?;
        Ok(self.commit(next))
    }

    /// Set the setting at dotted `path` to `value` (JSON), as the Settings window does.
    /// Refuses managed settings. A shortcut on keys another action has is refused with
    /// that action named, whichever of the two the store checks first.
    pub fn set(&self, path: &str, value: serde_json::Value) -> Result<bool, Invalid> {
        if self.managed().covers(path) {
            return Err(Invalid::new(path, MANAGED_MESSAGE));
        }
        let shortcut_at = |field: &str| {
            ShortcutAction::ALL
                .into_iter()
                .find(|a| shortcut_path(*a) == field)
        };
        self.try_update(|s| {
            *s = s.with_value(path, value)?;
            Ok(())
        })
        .map_err(|e| match (shortcut_at(path), shortcut_at(&e.field)) {
            (Some(_), Some(other)) if e.field != path => {
                Invalid::new(path, format!("Used by {}", other.label()))
            }
            _ => e,
        })
    }

    /// Reset a section, or everything with `None`. Managed settings keep their values; the
    /// user's own values for them are reset too.
    pub fn reset(&self, section: Option<SettingsSection>) {
        let _guard = self.write_lock.locked();
        let mut next = (*self.get()).clone();
        next.reset(section, &self.defaults);
        self.disk.user.locked().reset(section, &self.defaults);
        self.commit(self.disk.managed.apply(&next));
    }

    pub fn subscribe(&self) -> watch::Receiver<Arc<Settings>> {
        self.tx.subscribe()
    }

    /// Write changes that are not on disk yet (e.g. on quit). No-op for in-memory stores
    /// and when nothing changed since the file was read or last written.
    pub fn flush(&self) -> std::io::Result<()> {
        let Some(p) = &self.persist else {
            return Ok(());
        };
        let current = self.get();
        let mut saved = p.saved.locked();
        if **saved == *current {
            return Ok(());
        }
        save_file(&p.path, &self.disk.of(&current))?;
        *saved = current;
        Ok(())
    }

    pub fn path(&self) -> Option<&Path> {
        self.persist.as_ref().map(|p| p.path.as_path())
    }

    fn commit(&self, next: Settings) -> bool {
        let changed = self.tx.send_if_modified(|cur| {
            if **cur == next {
                false
            } else {
                *cur = Arc::new(next);
                true
            }
        });
        if changed && let Some(p) = &self.persist {
            p.changed();
        }
        changed
    }
}

impl Drop for SettingsStore {
    fn drop(&mut self) {
        if let Some(p) = self.persist.take() {
            p.stop();
        }
    }
}

/// Background writer: sleeps until a change arrives, then writes once nothing changed for
/// `debounce`. Nothing wakes it while the settings stay as they are.
struct Persister {
    path: PathBuf,
    /// What the file holds (as read, or as last written).
    saved: Arc<Mutex<Arc<Settings>>>,
    wake: mpsc::Sender<Wake>,
    thread: Option<std::thread::JoinHandle<()>>,
}

/// What the writer is woken for.
enum Wake {
    /// The store committed a change.
    Changed,
    /// Write what is pending and end.
    Stop,
}

impl Persister {
    fn spawn(
        path: PathBuf,
        debounce: Duration,
        rx: watch::Receiver<Arc<Settings>>,
        saved: Arc<Settings>,
        disk: DiskView,
    ) -> Self {
        let saved = Arc::new(Mutex::new(saved));
        let thread_saved = saved.clone();
        let (wake, wake_rx) = mpsc::channel::<Wake>();
        let thread_path = path.clone();
        let thread = std::thread::Builder::new()
            .name("recap-settings-writer".into())
            .spawn(move || {
                let mut dirty_since: Option<std::time::Instant> = None;
                loop {
                    // Idle: block until something happens. Dirty: wait out the debounce.
                    let event = match dirty_since {
                        None => wake_rx.recv().ok(),
                        Some(t) => match wake_rx.recv_timeout(debounce.saturating_sub(t.elapsed()))
                        {
                            Ok(w) => Some(w),
                            Err(mpsc::RecvTimeoutError::Timeout) => {
                                write_pending(&thread_path, &rx, &thread_saved, &disk);
                                dirty_since = None;
                                continue;
                            }
                            Err(mpsc::RecvTimeoutError::Disconnected) => None,
                        },
                    };
                    match event {
                        Some(Wake::Changed) => dirty_since = Some(std::time::Instant::now()),
                        // Stopped, or the store went away without stopping.
                        Some(Wake::Stop) | None => {
                            if dirty_since.is_some() {
                                write_pending(&thread_path, &rx, &thread_saved, &disk);
                            }
                            break;
                        }
                    }
                }
            })
            .expect("spawn settings writer");
        Self {
            path,
            saved,
            wake,
            thread: Some(thread),
        }
    }

    /// The store committed a change: write it once the debounce has passed.
    fn changed(&self) {
        let _ = self.wake.send(Wake::Changed);
    }

    fn stop(mut self) {
        let _ = self.wake.send(Wake::Stop);
        if let Some(t) = self.thread.take() {
            let _ = t.join();
        }
    }
}

/// Write the settings in effect, unless the file already holds them.
fn write_pending(
    path: &Path,
    rx: &watch::Receiver<Arc<Settings>>,
    saved: &Mutex<Arc<Settings>>,
    disk: &DiskView,
) {
    let snapshot = rx.borrow().clone();
    let mut saved = saved.locked();
    if **saved != *snapshot {
        match save_file(path, &disk.of(&snapshot)) {
            Ok(()) => *saved = snapshot,
            Err(e) => eprintln!("recap: could not save settings: {e}"),
        }
    }
}

/// Settings from `path`; fields it leaves out, and everything when it is missing or broken,
/// come from `defaults`.
fn load_file(path: &Path, defaults: &Settings) -> (Settings, LoadOutcome) {
    let text = match std::fs::read_to_string(path) {
        Ok(t) => t,
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
            return (defaults.clone(), LoadOutcome::Missing);
        }
        Err(e) => return broken(path, e.to_string(), defaults),
    };
    let parsed = toml::from_str::<toml::Table>(&text).and_then(|file| {
        let mut tree = toml::Table::try_from(defaults).expect("settings serialize");
        merge_tables(&mut tree, file);
        toml::Value::Table(tree).try_into::<Settings>()
    });
    match parsed {
        Ok(s) if s.version > SETTINGS_VERSION => broken(
            path,
            format!("written by a newer Recap (version {})", s.version),
            defaults,
        ),
        Ok(s) => match s.validate() {
            Ok(()) => (s, LoadOutcome::Loaded),
            Err(e) => broken(path, e.to_string(), defaults),
        },
        Err(e) => broken(path, e.message().to_owned(), defaults),
    }
}

fn broken(path: &Path, reason: String, defaults: &Settings) -> (Settings, LoadOutcome) {
    let backup = path.with_extension("toml.bak");
    let backup = match std::fs::copy(path, &backup) {
        Ok(_) => Some(backup),
        Err(e) => {
            eprintln!("recap: could not keep a copy of {}: {e}", path.display());
            None
        }
    };
    (defaults.clone(), LoadOutcome::Broken { reason, backup })
}

/// Atomic write: temp file in the same directory, then rename.
fn save_file(path: &Path, settings: &Settings) -> std::io::Result<()> {
    let text = toml::to_string_pretty(settings).map_err(std::io::Error::other)?;
    crate::fsutil::write_atomic(path, text.as_bytes())
}
