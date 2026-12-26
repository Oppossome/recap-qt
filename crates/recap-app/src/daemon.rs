//! One resident process plus a thin CLI (architecture §02 › Process model).
//!
//! `recap daemon` runs Qt and owns the bus name `org.recap.Recap`. Every other command is a
//! client: it asks the daemon over D-Bus, starting one first if none is running. Global
//! shortcuts reach the daemon in-process ([`deliver`]).

use std::path::{Path, PathBuf};
use std::sync::OnceLock;
use std::time::{Duration, Instant};

use crate::bridge::daemon::deliver;
use crate::command::{self, Command, Mode, Sent};

pub const BUS_NAME: &str = crate::APP_ID;
pub const OBJECT_PATH: &str = "/org/recap/Recap";
const INTERFACE: &str = "org.recap.Recap1";

// ----- daemon side ------------------------------------------------------------------------------

struct Service;

#[zbus::interface(name = "org.recap.Recap1")]
impl Service {
    /// `mode`: empty for the Capture menu, else `screenshot`, `record`, `ocr` or `colour`.
    fn capture(&self, mode: &str) -> zbus::fdo::Result<()> {
        let mode = (!mode.is_empty())
            .then(|| {
                Mode::from_id(mode)
                    .ok_or_else(|| zbus::fdo::Error::InvalidArgs(format!("unknown mode '{mode}'")))
            })
            .transpose()?;
        deliver(Command::Capture(mode));
        Ok(())
    }

    fn history(&self) {
        deliver(Command::History);
    }

    /// An absolute path to an image.
    fn edit(&self, path: &str) -> zbus::fdo::Result<()> {
        deliver(Command::Edit(absolute(path)?));
        Ok(())
    }

    /// An absolute path to a video.
    fn trim(&self, path: &str) -> zbus::fdo::Result<()> {
        deliver(Command::Trim(absolute(path)?));
        Ok(())
    }

    /// `section`: empty, or a section id (`recording`, `quick-access`…).
    fn settings(&self, section: &str) -> zbus::fdo::Result<()> {
        let section = (!section.is_empty())
            .then(|| command::section(section).map_err(zbus::fdo::Error::InvalidArgs))
            .transpose()?;
        deliver(Command::Settings(section));
        Ok(())
    }

    fn stop_recording(&self) {
        deliver(Command::StopRecording);
    }

    fn quit(&self) {
        deliver(Command::Quit);
    }
}

fn absolute(path: &str) -> zbus::fdo::Result<PathBuf> {
    let p = PathBuf::from(path);
    if p.is_absolute() {
        Ok(p)
    } else {
        Err(zbus::fdo::Error::InvalidArgs(
            "the path must be absolute".into(),
        ))
    }
}

static CONNECTION: OnceLock<zbus::Connection> = OnceLock::new();

/// The daemon's bus connection, once [`serve`] has taken the name. The tray serves its
/// objects on it too.
pub fn connection() -> Option<&'static zbus::Connection> {
    CONNECTION.get()
}

/// Take the bus name and serve [`Service`]. Fails if another daemon has the name. Commands
/// that arrive before QML is up wait in [`crate::bridge::daemon`].
pub fn serve(runtime: &tokio::runtime::Runtime) -> Result<(), String> {
    let conn = runtime.block_on(async {
        zbus::connection::Builder::session()
            .name(BUS_NAME)
            // One daemon: never hand the name over, and fail instead of queueing.
            .allow_name_replacements(false)
            .replace_existing_names(false)
            .serve_at(OBJECT_PATH, Service)
            .build()
            .await
    });
    match conn {
        Ok(c) => {
            let _ = CONNECTION.set(c);
            Ok(())
        }
        Err(zbus::Error::NameTaken) => Err("Recap is already running".into()),
        Err(e) => Err(format!("could not take the D-Bus name {BUS_NAME}: {e}")),
    }
}

// ----- client side ------------------------------------------------------------------------------

/// How long a freshly started daemon may take to show up on the bus.
const START_TIMEOUT: Duration = Duration::from_secs(15);

/// Ask the daemon to run `cmd`, starting one if none is running.
pub fn send(cmd: &Command) -> Result<Sent, String> {
    let rt = tokio::runtime::Builder::new_current_thread()
        .enable_all()
        .build()
        .map_err(|e| e.to_string())?;
    rt.block_on(async {
        let conn = zbus::Connection::session()
            .await
            .map_err(|e| format!("no D-Bus session bus: {e}"))?;
        let dbus = zbus::fdo::DBusProxy::new(&conn)
            .await
            .map_err(|e| e.to_string())?;
        let name = zbus::names::BusName::try_from(BUS_NAME).map_err(|e| e.to_string())?;
        if !running(&dbus, &name).await? {
            if *cmd == Command::Quit {
                return Ok(Sent::Delivered);
            }
            let mut child = if crate::install::get() == crate::install::Install::Flatpak {
                // A child of this CLI would die with its sandbox when the CLI exits: let
                // the bus start the daemon in a sandbox of its own (packaging/…service).
                let well_known =
                    zbus::names::WellKnownName::try_from(BUS_NAME).map_err(|e| e.to_string())?;
                dbus.start_service_by_name(well_known, 0)
                    .await
                    .map_err(|e| format!("could not start the Recap service: {e}"))?;
                None
            } else {
                Some(spawn_daemon()?)
            };
            let started = Instant::now();
            loop {
                if running(&dbus, &name).await? {
                    break;
                }
                if let Some(child) = &mut child
                    && let Ok(Some(status)) = child.try_wait()
                {
                    return Err(format!("the Recap service exited ({status})"));
                }
                if started.elapsed() > START_TIMEOUT {
                    return Err("the Recap service did not start".into());
                }
                tokio::time::sleep(Duration::from_millis(50)).await;
            }
        }
        call(&conn, cmd).await.map(|()| Sent::Delivered)
    })
}

/// Whether a daemon has the bus name. A D-Bus error is not "no daemon".
async fn running(
    dbus: &zbus::fdo::DBusProxy<'_>,
    name: &zbus::names::BusName<'_>,
) -> Result<bool, String> {
    dbus.name_has_owner(name.clone())
        .await
        .map_err(|e| format!("could not ask D-Bus whether Recap runs: {e}"))
}

async fn call(conn: &zbus::Connection, cmd: &Command) -> Result<(), String> {
    let proxy = zbus::Proxy::new(conn, BUS_NAME, OBJECT_PATH, INTERFACE)
        .await
        .map_err(|e| e.to_string())?;
    let path = |p: &Path| p.to_string_lossy().into_owned();
    let result = match cmd {
        Command::Capture(mode) => {
            proxy
                .call_method("Capture", &(mode.map_or("", Mode::id),))
                .await
        }
        Command::History => proxy.call_method("History", &()).await,
        Command::Edit(p) => proxy.call_method("Edit", &(path(p),)).await,
        Command::Trim(p) => proxy.call_method("Trim", &(path(p),)).await,
        Command::Settings(s) => {
            proxy
                .call_method("Settings", &(s.map_or("", |s| s.id()),))
                .await
        }
        Command::StopRecording => proxy.call_method("StopRecording", &()).await,
        Command::Quit => proxy.call_method("Quit", &()).await,
    };
    result.map(|_| ()).map_err(|e| e.to_string())
}

/// Start `recap daemon` detached from this terminal and session.
fn spawn_daemon() -> Result<std::process::Child, String> {
    use std::os::unix::process::CommandExt;
    use std::process::Stdio;

    let exe = std::env::current_exe().map_err(|e| e.to_string())?;
    let mut cmd = std::process::Command::new(exe);
    cmd.arg("daemon").stdin(Stdio::null()).current_dir("/");
    // With RECAP_DEBUG the daemon prints to this terminal. Otherwise it outlives the
    // terminal, so its messages go to a log the user can find and attach to a report.
    if std::env::var_os("RECAP_DEBUG").is_none() {
        let (out, err) = match open_log() {
            Some(log) => match log.try_clone() {
                Ok(copy) => (Stdio::from(copy), Stdio::from(log)),
                Err(_) => (Stdio::null(), Stdio::from(log)),
            },
            None => (Stdio::null(), Stdio::null()),
        };
        // Qt sends its messages to journald when stderr is not a terminal: keep them in
        // the log beside Recap's own.
        cmd.stdout(out)
            .stderr(err)
            .env("QT_FORCE_STDERR_LOGGING", "1");
    }
    // SAFETY: setsid is async-signal-safe and touches no memory of this process.
    unsafe {
        cmd.pre_exec(|| {
            libc::setsid();
            Ok(())
        });
    }
    cmd.spawn()
        .map_err(|e| format!("could not start the Recap service: {e}"))
}

/// A log past this size is moved to `recap.log.1` before the next daemon starts.
const LOG_LIMIT: u64 = 1 << 20;

/// `recap.log` in the state folder, opened to append, with a line marking this start. Kept
/// across starts (the run before a crash is the one worth reading), and rotated once.
fn open_log() -> Option<std::fs::File> {
    use std::io::Write;

    let path = log_file();
    std::fs::create_dir_all(path.parent()?).ok()?;
    if std::fs::metadata(&path).is_ok_and(|m| m.len() > LOG_LIMIT) {
        let _ = std::fs::rename(&path, path.with_extension("log.1"));
    }
    let mut file = std::fs::OpenOptions::new()
        .create(true)
        .append(true)
        .open(&path)
        .ok()?;
    let _ = writeln!(
        file,
        "--- recap {} started {}",
        env!("CARGO_PKG_VERSION"),
        jiff::ZonedDateTime::now().strftime("%Y-%m-%d %H:%M:%S %Z")
    );
    Some(file)
}

/// Where a daemon started by the CLI writes its messages: `$XDG_STATE_HOME/recap/recap.log`.
pub fn log_file() -> PathBuf {
    recap_core::naming::state_dir().join("recap.log")
}
