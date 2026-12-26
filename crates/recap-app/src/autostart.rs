//! Settings › General › Launch at login: writes or removes
//! `$XDG_CONFIG_HOME/autostart/recap.desktop` (architecture §04 › Settings store), or asks
//! the Background portal in a Flatpak (§04 › Packaging). Packages ship the launcher entries
//! ("Recap", "Recap Settings") in `packaging/`.
//!
//! A dev build writes nothing: an autostart entry or launcher running the build tree's binary
//! outlives the dev shell, so at login it would run without the package's environment
//! (`ffmpeg` on `PATH`) and, holding the daemon's name, keep the package's daemon from
//! starting. Install the package to try "Launch at login", or the GlobalShortcuts portal on a
//! desktop that identifies apps by their desktop file.

use std::path::Path;

use recap_core::{fsutil, naming};

use crate::install::{self, Install};
use crate::{APP_ID, context};

/// Files we write carry this, so we never touch entries someone else made.
const MARK: &str = "X-Recap-Generated=true";

/// `Exec` quoting (Desktop Entry spec): quote when needed, escape `"`, `` ` ``, `$`, `\`.
fn exec_quote(path: &Path) -> String {
    let s = path.to_string_lossy();
    if s.chars()
        .all(|c| c.is_ascii_alphanumeric() || "/._-+".contains(c))
    {
        return s.into_owned();
    }
    let mut out = String::from("\"");
    for c in s.chars() {
        if matches!(c, '"' | '`' | '$' | '\\') {
            out.push('\\');
        }
        out.push(c);
    }
    out.push('"');
    out
}

pub fn autostart_entry(exe: &Path) -> String {
    format!(
        "[Desktop Entry]\n\
         Type=Application\n\
         Name=Recap\n\
         Comment=Background service for Recap's capture shortcuts\n\
         Exec={} daemon\n\
         Icon={APP_ID}\n\
         NoDisplay=true\n\
         X-GNOME-Autostart-enabled=true\n\
         X-KDE-autostart-phase=2\n\
         {MARK}\n",
        exec_quote(exe)
    )
}

/// Ours, or absent: safe to (over)write or remove.
fn is_ours(path: &Path) -> bool {
    match std::fs::read_to_string(path) {
        Ok(text) => text.lines().any(|l| l.trim() == MARK),
        Err(_) => !path.exists(),
    }
}

/// Write `text` to `path` unless someone else's file is there or it is already current.
fn write_entry(path: &Path, text: &str) -> std::io::Result<()> {
    if !is_ours(path) || std::fs::read_to_string(path).is_ok_and(|t| t == text) {
        return Ok(());
    }
    fsutil::write_atomic(path, text.as_bytes())
}

/// Make the autostart entry match `enabled`.
pub fn apply(enabled: bool, exe: &Path, file: &Path) -> std::io::Result<()> {
    if enabled {
        write_entry(file, &autostart_entry(exe))
    } else if file.exists() && is_ours(file) {
        std::fs::remove_file(file)
    } else {
        Ok(())
    }
}

/// Daemon start: apply the setting now and whenever it changes. A dev build does nothing
/// (see the module docs).
pub fn follow() {
    let ctx = context::get();
    let exe = match install::get() {
        Install::Flatpak => None,
        Install::Packaged => match install::exec() {
            Some(exe) => Some(exe),
            None => return,
        },
        Install::Dev => {
            if ctx.settings.get().general.launch_at_login {
                eprintln!("recap: dev build: Launch at login is left to the installed package");
            }
            return;
        }
    };
    let mut rx = ctx.settings.subscribe();
    ctx.runtime.spawn(async move {
        let mut applied = None;
        loop {
            let enabled = rx.borrow_and_update().general.launch_at_login;
            if applied != Some(enabled) {
                let result = match &exe {
                    Some(exe) => {
                        let file = naming::autostart_file();
                        apply(enabled, exe, &file)
                            .map_err(|e| format!("could not update {}: {e}", file.display()))
                    }
                    None => request_background(enabled).await,
                };
                match result {
                    Ok(()) => applied = Some(enabled),
                    Err(e) => eprintln!("recap: {e}"),
                }
            }
            if rx.changed().await.is_err() {
                break;
            }
        }
    });
}

/// In the Flatpak the sandbox cannot write `~/.config/autostart`: ask the Background portal
/// to start the daemon at login (or to stop doing so). It also tells the desktop that the
/// daemon runs in the background on purpose.
async fn request_background(enabled: bool) -> Result<(), String> {
    use ashpd::desktop::background::Background;

    let response = Background::request()
        .reason("Keep Recap's capture shortcuts working, and start Recap when you log in")
        .auto_start(enabled)
        .command(["recap", "daemon"])
        .dbus_activatable(false)
        .send()
        .await
        .and_then(|r| r.response())
        .map_err(|e| format!("the Background portal refused: {e}"))?;
    if enabled && !response.auto_start() {
        return Err("the desktop did not allow Recap to start at login".into());
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn writes_and_removes_only_its_own_entry() {
        let dir = tempfile::tempdir().unwrap();
        let file = dir.path().join("autostart/recap.desktop");
        let exe = Path::new("/opt/My Apps/recap");
        apply(true, exe, &file).unwrap();
        let text = std::fs::read_to_string(&file).unwrap();
        assert!(
            text.contains("Exec=\"/opt/My Apps/recap\" daemon\n"),
            "{text}"
        );
        apply(false, exe, &file).unwrap();
        assert!(!file.exists());

        // Someone else's entry is left alone.
        std::fs::write(&file, "[Desktop Entry]\nExec=recap daemon\n").unwrap();
        apply(false, exe, &file).unwrap();
        apply(true, exe, &file).unwrap();
        assert_eq!(
            std::fs::read_to_string(&file).unwrap(),
            "[Desktop Entry]\nExec=recap daemon\n"
        );
    }

    #[test]
    fn exec_quoting() {
        assert_eq!(exec_quote(Path::new("/usr/bin/recap")), "/usr/bin/recap");
        assert_eq!(exec_quote(Path::new("/a b/$x")), "\"/a b/\\$x\"");
    }
}
