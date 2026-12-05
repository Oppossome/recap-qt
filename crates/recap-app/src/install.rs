//! How Recap was installed (architecture §04 › Packaging): a Flatpak, a package (the Nix
//! wrapper sets `RECAP_EXEC`), or a dev build run from the tree. Asked by the few places
//! that reach the desktop differently: autostart, launchers, key bindings and the tray.

use std::ffi::OsString;
use std::path::{Path, PathBuf};
use std::sync::OnceLock;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Install {
    /// Inside a Flatpak sandbox (`/.flatpak-info` exists).
    Flatpak,
    /// Installed by a package that names its launch command in `RECAP_EXEC`.
    Packaged,
    /// Run from a build tree (`cargo run`, `target/…/recap`).
    Dev,
}

impl Install {
    fn detect(flatpak_info: bool, recap_exec: Option<&OsString>) -> Self {
        if flatpak_info {
            Install::Flatpak
        } else if recap_exec.is_some_and(|e| !e.is_empty()) {
            Install::Packaged
        } else {
            Install::Dev
        }
    }
}

/// This process's install kind, worked out once.
pub fn get() -> Install {
    static KIND: OnceLock<Install> = OnceLock::new();
    *KIND.get_or_init(|| {
        Install::detect(
            Path::new("/.flatpak-info").exists(),
            std::env::var_os("RECAP_EXEC").as_ref(),
        )
    })
}

/// The command that starts this Recap from outside it: the autostart entry and compositor
/// key bindings run it. A package names it in `RECAP_EXEC` (e.g. `recap`, found on `PATH`):
/// under Nix the running binary is the unwrapped one, in a store path a later update
/// removes. Otherwise the running binary.
pub fn exec() -> Option<PathBuf> {
    choose_exec(std::env::var_os("RECAP_EXEC"), std::env::current_exe().ok())
}

fn choose_exec(recap_exec: Option<OsString>, current: Option<PathBuf>) -> Option<PathBuf> {
    match recap_exec {
        Some(e) if !e.is_empty() => Some(PathBuf::from(e)),
        _ => current,
    }
}

/// How a user outside the sandbox runs `recap <args>` (`flatpak run org.recap.Recap …`):
/// shown where Recap cannot bind keys itself.
pub fn host_command() -> String {
    match get() {
        Install::Flatpak => format!("flatpak run {}", crate::autostart::APP_ID),
        _ => exec().map_or_else(|| "recap".to_owned(), |p| p.to_string_lossy().into_owned()),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn kind() {
        let exec = OsString::from("recap");
        assert_eq!(Install::detect(true, Some(&exec)), Install::Flatpak);
        assert_eq!(Install::detect(false, Some(&exec)), Install::Packaged);
        assert_eq!(Install::detect(false, Some(&OsString::new())), Install::Dev);
        assert_eq!(Install::detect(false, None), Install::Dev);
    }

    #[test]
    fn exec_prefers_recap_exec() {
        let current = Some(PathBuf::from("/nix/store/x-recap/bin/.recap-wrapped"));
        assert_eq!(
            choose_exec(Some("recap".into()), current.clone()),
            Some(PathBuf::from("recap"))
        );
        assert_eq!(choose_exec(Some("".into()), current.clone()), current);
        assert_eq!(choose_exec(None, current.clone()), current);
    }
}
