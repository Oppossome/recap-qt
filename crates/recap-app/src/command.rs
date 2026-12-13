//! What Recap can be asked to do, and how each request is spelled on every surface: the
//! command line, D-Bus (`org.recap.Recap1`, see [`crate::daemon`]), QML (`Daemon.command`)
//! and global shortcuts. The spellings are external contracts (scripts, compositor key
//! bindings, the desktop's shortcut settings), so each is written out, not derived.

use std::path::{Path, PathBuf};

use recap_core::settings::{SettingsSection, ShortcutAction};

/// A capture mode: a card in the Capture menu, or Scrolling capture, which has none (it
/// starts from the capture tool, its shortcut, the tray or `recap scroll`).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Mode {
    Screenshot,
    Record,
    Ocr,
    Colour,
    Scroll,
}

impl Mode {
    pub const ALL: [Mode; 5] = [
        Mode::Screenshot,
        Mode::Record,
        Mode::Ocr,
        Mode::Colour,
        Mode::Scroll,
    ];

    /// The id QML, D-Bus and the overlay's states use.
    pub const fn id(self) -> &'static str {
        match self {
            Mode::Screenshot => "screenshot",
            Mode::Record => "record",
            Mode::Ocr => "ocr",
            Mode::Colour => "colour",
            Mode::Scroll => "scroll",
        }
    }

    pub fn from_id(id: &str) -> Option<Mode> {
        Self::ALL.into_iter().find(|m| m.id() == id)
    }

    /// Command-line names, the one `recap help` lists first.
    const fn cli_names(self) -> &'static [&'static str] {
        match self {
            Mode::Screenshot => &["screenshot"],
            Mode::Record => &["record"],
            Mode::Ocr => &["text"],
            Mode::Colour => &["colour", "color"],
            Mode::Scroll => &["scroll"],
        }
    }

    fn from_cli(name: &str) -> Option<Mode> {
        Self::ALL
            .into_iter()
            .find(|m| m.cli_names().contains(&name))
    }
}

/// Something the daemon does: from the command line, D-Bus, the tray or a global shortcut.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Command {
    /// Freeze the screens: the Capture menu, or straight into a mode.
    Capture(Option<Mode>),
    History,
    Edit(PathBuf),
    Trim(PathBuf),
    /// Open Settings, at a section.
    Settings(Option<SettingsSection>),
    /// Stop the recording in progress (nothing when not recording).
    StopRecording,
    Quit,
}

impl Command {
    /// What a global shortcut does.
    pub fn for_shortcut(action: ShortcutAction) -> Self {
        match action {
            ShortcutAction::CaptureMenu => Command::Capture(None),
            ShortcutAction::Screenshot => Command::Capture(Some(Mode::Screenshot)),
            ShortcutAction::Record => Command::Capture(Some(Mode::Record)),
            ShortcutAction::ScrollingCapture => Command::Capture(Some(Mode::Scroll)),
            ShortcutAction::GrabText => Command::Capture(Some(Mode::Ocr)),
            ShortcutAction::PickColour => Command::Capture(Some(Mode::Colour)),
            ShortcutAction::History => Command::History,
        }
    }

    /// Whether it freezes the screens, so whatever is showing (the tray menu) must be gone
    /// first.
    pub fn freezes_screens(&self) -> bool {
        matches!(self, Command::Capture(_))
    }

    /// The name and argument QML gets (`Daemon.command`).
    pub fn to_qml(&self) -> (&'static str, String) {
        let path = |p: &Path| p.to_string_lossy().into_owned();
        match self {
            Command::Capture(mode) => ("capture", mode.map_or("", Mode::id).to_owned()),
            Command::History => ("history", String::new()),
            Command::Edit(p) => ("edit", path(p)),
            Command::Trim(p) => ("trim", path(p)),
            Command::Settings(s) => ("settings", s.map_or("", |s| s.id()).to_owned()),
            Command::StopRecording => ("stop", String::new()),
            Command::Quit => ("quit", String::new()),
        }
    }

    /// The CLI arguments that do the same (compositor key bindings run these).
    #[cfg_attr(windows, allow(dead_code))] // Linux key bindings only.
    pub fn cli_args(&self) -> Vec<String> {
        let path = |p: &Path| p.to_string_lossy().into_owned();
        match self {
            Command::Capture(None) => vec!["capture".into()],
            Command::Capture(Some(m)) => vec![m.cli_names()[0].into()],
            Command::History => vec!["history".into()],
            Command::Edit(p) => vec!["edit".into(), path(p)],
            Command::Trim(p) => vec!["trim".into(), path(p)],
            Command::Settings(None) => vec!["settings".into()],
            Command::Settings(Some(s)) => vec!["settings".into(), s.id().into()],
            Command::StopRecording => vec!["stop".into()],
            Command::Quit => vec!["quit".into()],
        }
    }
}

/// What became of a command sent to the resident process.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Sent {
    /// The resident process has it (on Linux, after starting one if needed).
    Delivered,
    /// Nothing is running, so this process becomes the resident one and runs the command
    /// itself (Windows: launching Recap from the Start menu).
    #[cfg_attr(not(windows), allow(dead_code))]
    RunHere,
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
  scroll             scrolling capture: pick an area, then scroll it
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

/// A Settings section by id, or the error that lists them.
pub fn section(id: &str) -> Result<SettingsSection, String> {
    SettingsSection::from_id(id).ok_or_else(|| {
        let all: Vec<&str> = SettingsSection::ALL.iter().map(|s| s.id()).collect();
        format!(
            "unknown settings section '{id}' (one of {})",
            all.join(", ")
        )
    })
}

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
        Some(name) if let Some(mode) = Mode::from_cli(name) => Command::Capture(Some(mode)),
        Some("history") => Command::History,
        Some("edit") => Command::Edit(file("edit")?),
        Some("trim") => Command::Trim(file("trim")?),
        Some("settings") => Command::Settings(args.get(1).map(|s| section(s)).transpose()?),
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

#[cfg(test)]
mod tests {
    use super::*;

    fn args(s: &str) -> Vec<String> {
        s.split_whitespace().map(str::to_owned).collect()
    }

    /// Every spelling of every command, as scripts, key bindings and QML know them.
    #[test]
    fn spellings_are_stable() {
        let file = PathBuf::from("/tmp/a.png");
        let table: Vec<(Command, &str, &str, &str)> = vec![
            (Command::Capture(None), "capture", "", "capture"),
            (
                Command::Capture(Some(Mode::Screenshot)),
                "capture",
                "screenshot",
                "screenshot",
            ),
            (
                Command::Capture(Some(Mode::Record)),
                "capture",
                "record",
                "record",
            ),
            (
                Command::Capture(Some(Mode::Scroll)),
                "capture",
                "scroll",
                "scroll",
            ),
            (Command::Capture(Some(Mode::Ocr)), "capture", "ocr", "text"),
            (
                Command::Capture(Some(Mode::Colour)),
                "capture",
                "colour",
                "colour",
            ),
            (Command::History, "history", "", "history"),
            (
                Command::Edit(file.clone()),
                "edit",
                "/tmp/a.png",
                "edit /tmp/a.png",
            ),
            (
                Command::Trim(file.clone()),
                "trim",
                "/tmp/a.png",
                "trim /tmp/a.png",
            ),
            (Command::Settings(None), "settings", "", "settings"),
            (
                Command::Settings(Some(SettingsSection::QuickAccess)),
                "settings",
                "quick-access",
                "settings quick-access",
            ),
            (Command::StopRecording, "stop", "", "stop"),
            (Command::Quit, "quit", "", "quit"),
        ];
        for (cmd, qml, arg, cli) in table {
            assert_eq!(cmd.to_qml(), (qml, arg.to_owned()), "{cmd:?}");
            assert_eq!(cmd.cli_args().join(" "), cli, "{cmd:?}");
        }
    }

    #[test]
    fn shortcuts_are_stable() {
        let expected = [
            (ShortcutAction::CaptureMenu, Command::Capture(None)),
            (
                ShortcutAction::Screenshot,
                Command::Capture(Some(Mode::Screenshot)),
            ),
            (ShortcutAction::Record, Command::Capture(Some(Mode::Record))),
            (
                ShortcutAction::ScrollingCapture,
                Command::Capture(Some(Mode::Scroll)),
            ),
            (ShortcutAction::GrabText, Command::Capture(Some(Mode::Ocr))),
            (
                ShortcutAction::PickColour,
                Command::Capture(Some(Mode::Colour)),
            ),
            (ShortcutAction::History, Command::History),
        ];
        assert_eq!(expected.len(), ShortcutAction::ALL.len());
        for (action, cmd) in expected {
            assert_eq!(Command::for_shortcut(action), cmd);
        }
    }

    #[test]
    fn commands() {
        let cwd = Path::new("/");
        let send = |s: &str| parse(&args(s), cwd).unwrap();
        assert_eq!(send(""), Invocation::Send(Command::Capture(None)));
        assert_eq!(
            send("text"),
            Invocation::Send(Command::Capture(Some(Mode::Ocr)))
        );
        assert_eq!(
            send("color"),
            Invocation::Send(Command::Capture(Some(Mode::Colour)))
        );
        assert_eq!(
            send("settings quick-access"),
            Invocation::Send(Command::Settings(Some(SettingsSection::QuickAccess)))
        );
        for alias in ["help", "-h", "--help"] {
            assert_eq!(send(alias), Invocation::Help);
        }
        for alias in ["version", "-V", "--version"] {
            assert_eq!(send(alias), Invocation::Version);
        }
        assert_eq!(send("daemon"), Invocation::Daemon);
        assert_eq!(send("--grab x.png"), Invocation::Grab);
        assert!(parse(&args("settings nope"), cwd).is_err());
        assert!(parse(&args("edit"), cwd).is_err());
        assert!(parse(&args("frobnicate"), cwd).is_err());
        // Not a mode's id on the command line.
        assert!(parse(&args("ocr"), cwd).is_err());
    }

    /// The README shows `recap help` as is. Not in the package's build sandbox, which
    /// leaves docs out; CI's test job runs this on the full checkout.
    #[test]
    fn readme_shows_the_usage() {
        let path = concat!(env!("CARGO_MANIFEST_DIR"), "/../../README.md");
        let Ok(readme) = std::fs::read_to_string(path) else {
            eprintln!("skipped: no README.md next to the crates");
            return;
        };
        assert!(
            readme.contains(USAGE),
            "README.md's usage block differs from USAGE"
        );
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

    /// Whether `recap help` lists `command` in its command column (`  (none), capture  …`).
    fn documented(command: &str) -> bool {
        USAGE.lines().filter(|l| l.starts_with("  ")).any(|l| {
            let column = l.trim_start().split("  ").next().unwrap_or_default();
            column.split([',', ' ']).any(|w| w == command)
        })
    }

    /// What a key binding runs (`cli_args`) does what the shortcut does, and `help` lists it.
    #[test]
    fn cli_round_trips_and_is_documented() {
        let mut all: Vec<Command> = ShortcutAction::ALL
            .into_iter()
            .map(Command::for_shortcut)
            .collect();
        all.extend([
            Command::Settings(None),
            Command::Settings(Some(SettingsSection::Recording)),
            Command::StopRecording,
            Command::Quit,
        ]);
        for cmd in all {
            let args = cmd.cli_args();
            assert_eq!(parse(&args, Path::new("/")).unwrap(), Invocation::Send(cmd));
            assert!(documented(&args[0]), "{} missing from USAGE", args[0]);
        }
    }
}
