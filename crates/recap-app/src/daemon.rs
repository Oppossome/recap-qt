//! One resident process plus a thin CLI (architecture §02 › Process model).
//!
//! `recap daemon` runs Qt and owns the bus name `org.recap.Recap`. Every other command is a
//! client: it asks the daemon over D-Bus, starting one first if none is running. Global
//! shortcuts reach the daemon in-process ([`dispatch`]).

use std::path::{Path, PathBuf};
use std::sync::OnceLock;
use std::time::{Duration, Instant};

use recap_core::settings::{SettingsSection, ShortcutAction};

pub const BUS_NAME: &str = "org.recap.Recap";
pub const OBJECT_PATH: &str = "/org/recap/Recap";
const INTERFACE: &str = "org.recap.Recap1";

/// Something the daemon does: from the command line, D-Bus or a global shortcut.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Command {
    /// Freeze the screens: the Capture menu, or straight into a mode (`screenshot`,
    /// `record`, `ocr`, `colour`).
    Capture(Option<&'static str>),
    History,
    Edit(PathBuf),
    Trim(PathBuf),
    /// Open Settings, at a section (`recording`, `quick-access`…).
    Settings(Option<String>),
    /// Stop the recording in progress (nothing when not recording).
    StopRecording,
    Quit,
}

impl Command {
    /// The name and argument QML gets (`Daemon.command`).
    pub fn to_qml(&self) -> (&'static str, String) {
        match self {
            Command::Capture(mode) => ("capture", mode.unwrap_or_default().to_owned()),
            Command::History => ("history", String::new()),
            Command::Edit(p) => ("edit", p.to_string_lossy().into_owned()),
            Command::Trim(p) => ("trim", p.to_string_lossy().into_owned()),
            Command::Settings(s) => ("settings", s.clone().unwrap_or_default()),
            Command::StopRecording => ("stop", String::new()),
            Command::Quit => ("quit", String::new()),
        }
    }

    /// What a global shortcut does.
    pub fn for_shortcut(action: ShortcutAction) -> Self {
        match action {
            ShortcutAction::CaptureMenu => Command::Capture(None),
            ShortcutAction::Screenshot => Command::Capture(Some("screenshot")),
            ShortcutAction::Record => Command::Capture(Some("record")),
            ShortcutAction::GrabText => Command::Capture(Some("ocr")),
            ShortcutAction::PickColour => Command::Capture(Some("colour")),
            ShortcutAction::History => Command::History,
        }
    }

    /// The CLI arguments that do the same (compositor key bindings run these).
    pub fn cli_args(&self) -> Vec<String> {
        match self {
            Command::Capture(None) => vec!["capture".into()],
            Command::Capture(Some(m)) => vec![mode_command(m).into()],
            Command::History => vec!["history".into()],
            Command::Edit(p) => vec!["edit".into(), p.to_string_lossy().into_owned()],
            Command::Trim(p) => vec!["trim".into(), p.to_string_lossy().into_owned()],
            Command::Settings(None) => vec!["settings".into()],
            Command::Settings(Some(s)) => vec!["settings".into(), s.clone()],
            Command::StopRecording => vec!["stop".into()],
            Command::Quit => vec!["quit".into()],
        }
    }
}

fn mode_command(mode: &str) -> &'static str {
    match mode {
        "screenshot" => "screenshot",
        "record" => "record",
        "ocr" => "text",
        _ => "colour",
    }
}

/// What the command line asked for.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Invocation {
    Daemon,
    Send(Command),
    /// Dev only: render to a PNG and quit, in this process (Main.qml reads the arguments).
    Grab,
    Help,
    Version,
}

pub const USAGE: &str = "\
Usage: recap [COMMAND]

Commands:
  (none), capture    freeze the screens and open the capture menu
  screenshot         go straight to region select
  record             go straight to recording area select
  text               grab text from a region
  colour             pick a colour
  history            show the history of past captures
  edit FILE          open an image in the editor
  trim FILE          open a video in the trimmer
  settings [SECTION] open Settings, e.g. `recap settings recording`
  stop               stop the recording in progress
  daemon             run the background service (started on demand)
  quit               stop the background service
  help               show this help
  version            show the version";

/// Parse the arguments after the program name. Relative files are made absolute against
/// `cwd`: the daemon has its own working directory.
pub fn parse(args: &[String], cwd: &Path) -> Result<Invocation, String> {
    let file = |what: &str| -> Result<PathBuf, String> {
        let f = args.get(1).ok_or_else(|| format!("{what} needs a file"))?;
        let p = cwd.join(f);
        if !p.is_file() {
            return Err(format!("{} is not a file", p.display()));
        }
        Ok(p)
    };
    let cmd = match args.first().map(String::as_str) {
        None | Some("capture") => Command::Capture(None),
        Some("screenshot") => Command::Capture(Some("screenshot")),
        Some("record") => Command::Capture(Some("record")),
        Some("text") => Command::Capture(Some("ocr")),
        Some("colour" | "color") => Command::Capture(Some("colour")),
        Some("history") => Command::History,
        Some("edit") => Command::Edit(file("edit")?),
        Some("trim") => Command::Trim(file("trim")?),
        Some("settings") => {
            let section = args.get(1).cloned();
            if let Some(s) = &section
                && SettingsSection::from_id(s).is_none()
            {
                let all: Vec<&str> = SettingsSection::ALL.iter().map(|s| s.id()).collect();
                return Err(format!(
                    "unknown settings section '{s}' (one of {})",
                    all.join(", ")
                ));
            }
            Command::Settings(section)
        }
        Some("stop") => Command::StopRecording,
        Some("quit") => Command::Quit,
        Some("daemon") => return Ok(Invocation::Daemon),
        Some("--grab") if args.len() > 1 => return Ok(Invocation::Grab),
        Some("help" | "-h" | "--help") => return Ok(Invocation::Help),
        Some("version" | "-V" | "--version") => return Ok(Invocation::Version),
        Some(other) => return Err(format!("unknown command '{other}'")),
    };
    Ok(Invocation::Send(cmd))
}

// ----- daemon side ------------------------------------------------------------------------------

/// Hand a command to the GUI thread (the `Daemon` QML singleton). Any thread.
pub fn dispatch(cmd: Command) {
    crate::bridge::daemon::deliver(cmd);
}

struct Service;

#[zbus::interface(name = "org.recap.Recap1")]
impl Service {
    /// `mode`: empty for the Capture menu, else `screenshot`, `record`, `ocr` or `colour`.
    fn capture(&self, mode: &str) -> zbus::fdo::Result<()> {
        let mode = match mode {
            "" => None,
            "screenshot" => Some("screenshot"),
            "record" => Some("record"),
            "ocr" => Some("ocr"),
            "colour" => Some("colour"),
            other => {
                return Err(zbus::fdo::Error::InvalidArgs(format!(
                    "unknown mode '{other}'"
                )));
            }
        };
        dispatch(Command::Capture(mode));
        Ok(())
    }

    fn history(&self) {
        dispatch(Command::History);
    }

    /// An absolute path to an image.
    fn edit(&self, path: &str) -> zbus::fdo::Result<()> {
        dispatch(Command::Edit(absolute(path)?));
        Ok(())
    }

    /// An absolute path to a video.
    fn trim(&self, path: &str) -> zbus::fdo::Result<()> {
        dispatch(Command::Trim(absolute(path)?));
        Ok(())
    }

    /// `section`: empty, or a section id (`recording`, `quick-access`…).
    fn settings(&self, section: &str) -> zbus::fdo::Result<()> {
        if !section.is_empty() && SettingsSection::from_id(section).is_none() {
            return Err(zbus::fdo::Error::InvalidArgs(format!(
                "unknown section '{section}'"
            )));
        }
        dispatch(Command::Settings(
            (!section.is_empty()).then(|| section.to_owned()),
        ));
        Ok(())
    }

    fn stop_recording(&self) {
        dispatch(Command::StopRecording);
    }

    fn quit(&self) {
        dispatch(Command::Quit);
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
pub fn send(cmd: &Command) -> Result<(), String> {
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
        if !dbus.name_has_owner(name.clone()).await.unwrap_or(false) {
            if *cmd == Command::Quit {
                return Ok(());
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
                if dbus.name_has_owner(name.clone()).await.unwrap_or(false) {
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
        call(&conn, cmd).await
    })
}

async fn call(conn: &zbus::Connection, cmd: &Command) -> Result<(), String> {
    let proxy = zbus::Proxy::new(conn, BUS_NAME, OBJECT_PATH, INTERFACE)
        .await
        .map_err(|e| e.to_string())?;
    let path = |p: &Path| p.to_string_lossy().into_owned();
    let result = match cmd {
        Command::Capture(mode) => proxy.call_method("Capture", &(mode.unwrap_or(""),)).await,
        Command::History => proxy.call_method("History", &()).await,
        Command::Edit(p) => proxy.call_method("Edit", &(path(p),)).await,
        Command::Trim(p) => proxy.call_method("Trim", &(path(p),)).await,
        Command::Settings(s) => {
            proxy
                .call_method("Settings", &(s.as_deref().unwrap_or(""),))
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
    let debug = std::env::var_os("RECAP_DEBUG").is_some();
    let output = || {
        if debug {
            Stdio::inherit()
        } else {
            Stdio::null()
        }
    };
    let mut cmd = std::process::Command::new(exe);
    cmd.arg("daemon")
        .stdin(Stdio::null())
        .stdout(output())
        .stderr(output())
        .current_dir("/");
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

#[cfg(test)]
mod tests {
    use super::*;

    fn args(s: &str) -> Vec<String> {
        s.split_whitespace().map(str::to_owned).collect()
    }

    #[test]
    fn commands() {
        let cwd = Path::new("/");
        assert_eq!(
            parse(&[], cwd).unwrap(),
            Invocation::Send(Command::Capture(None))
        );
        assert_eq!(
            parse(&args("text"), cwd).unwrap(),
            Invocation::Send(Command::Capture(Some("ocr")))
        );
        assert_eq!(
            parse(&args("settings quick-access"), cwd).unwrap(),
            Invocation::Send(Command::Settings(Some("quick-access".into())))
        );
        assert!(parse(&args("settings nope"), cwd).is_err());
        assert!(parse(&args("edit"), cwd).is_err());
        assert!(parse(&args("frobnicate"), cwd).is_err());
        assert_eq!(parse(&args("daemon"), cwd).unwrap(), Invocation::Daemon);
        assert_eq!(parse(&args("--grab x.png"), cwd).unwrap(), Invocation::Grab);
    }

    #[test]
    fn files_are_made_absolute() {
        let dir = tempfile::tempdir().unwrap();
        std::fs::write(dir.path().join("a.png"), b"").unwrap();
        assert_eq!(
            parse(&args("edit a.png"), dir.path()).unwrap(),
            Invocation::Send(Command::Edit(dir.path().join("a.png")))
        );
        assert!(parse(&args("trim missing.mp4"), dir.path()).is_err());
    }

    #[test]
    fn shortcuts_and_cli_agree() {
        for action in ShortcutAction::ALL {
            let cmd = Command::for_shortcut(action);
            assert_eq!(
                parse(&cmd.cli_args(), Path::new("/")).unwrap(),
                Invocation::Send(cmd)
            );
        }
    }
}
