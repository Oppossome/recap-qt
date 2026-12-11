//! Where Recap keeps its files on Windows: Known Folders. `XDG_CONFIG_HOME`,
//! `XDG_DATA_HOME` and `XDG_RUNTIME_DIR` override them, so tests and scripts can use
//! scratch folders the same way as on Linux.

use std::ffi::OsString;
use std::os::windows::ffi::{OsStrExt, OsStringExt};
use std::path::{Path, PathBuf};
use std::ptr::null_mut;
use std::sync::OnceLock;

use windows_sys::Win32::Foundation::{ERROR_SUCCESS, LocalFree};
use windows_sys::Win32::Security::Authorization::{GetNamedSecurityInfoW, SE_FILE_OBJECT};
use windows_sys::Win32::Security::{
    IsWellKnownSid, OWNER_SECURITY_INFORMATION, WinBuiltinAdministratorsSid, WinLocalSystemSid,
};
use windows_sys::Win32::System::Com::CoTaskMemFree;
use windows_sys::Win32::UI::Shell::{
    FOLDERID_LocalAppData, FOLDERID_Pictures, FOLDERID_ProgramData, FOLDERID_RoamingAppData,
    FOLDERID_Videos, KF_FLAG_DEFAULT, SHGetKnownFolderPath,
};
use windows_sys::core::GUID;

/// Where screenshots go unless Settings says otherwise. Asks Windows, because OneDrive or
/// the user may have moved Pictures out of the profile's own folder.
pub fn default_screenshots_dir() -> String {
    static DIR: OnceLock<String> = OnceLock::new();
    DIR.get_or_init(|| default_dir(&FOLDERID_Pictures, "Pictures"))
        .clone()
}

/// Where recordings go unless Settings says otherwise.
pub fn default_recordings_dir() -> String {
    static DIR: OnceLock<String> = OnceLock::new();
    DIR.get_or_init(|| default_dir(&FOLDERID_Videos, "Videos"))
        .clone()
}

fn default_dir(id: &GUID, fallback: &str) -> String {
    let dir = known_folder(id).unwrap_or_else(|| in_profile(fallback));
    crate::naming::contract_tilde(&dir.join("Recap"))
}

/// The user's profile folder. Not `HOME`: Git Bash sets that, programs started from
/// Explorer don't have it.
pub fn home_dir() -> Option<PathBuf> {
    std::env::var_os("USERPROFILE")
        .filter(|h| !h.is_empty())
        .map(PathBuf::from)
        .or_else(std::env::home_dir)
}

fn in_profile(rest: &str) -> PathBuf {
    home_dir().unwrap_or_else(std::env::temp_dir).join(rest)
}

fn known_folder(id: &GUID) -> Option<PathBuf> {
    let mut path: *mut u16 = null_mut();
    // SAFETY: `path` receives a NUL-terminated string that we copy and then free, which the
    // API asks for even when it fails.
    unsafe {
        let ok = SHGetKnownFolderPath(id, KF_FLAG_DEFAULT as u32, null_mut(), &mut path) == 0;
        let folder = (ok && !path.is_null()).then(|| {
            let len = (0..).take_while(|&i| *path.add(i) != 0).count();
            PathBuf::from(OsString::from_wide(std::slice::from_raw_parts(path, len)))
        });
        CoTaskMemFree(path.cast());
        folder
    }
}

fn xdg_override(var: &str) -> Option<PathBuf> {
    std::env::var_os(var)
        .map(PathBuf::from)
        .filter(|p| p.is_absolute())
}

/// `%APPDATA%\Recap`.
pub fn config_dir() -> PathBuf {
    xdg_override("XDG_CONFIG_HOME")
        .or_else(|| known_folder(&FOLDERID_RoamingAppData))
        .unwrap_or_else(|| in_profile(r"AppData\Roaming"))
        .join("Recap")
}

/// `%LOCALAPPDATA%\Recap`.
pub fn data_dir() -> PathBuf {
    xdg_override("XDG_DATA_HOME")
        .or_else(|| known_folder(&FOLDERID_LocalAppData))
        .unwrap_or_else(|| in_profile(r"AppData\Local"))
        .join("Recap")
}

/// `%LOCALAPPDATA%\Recap\run`: files that only live as long as the session (Quick access
/// drag-out copies of unsaved captures).
pub fn runtime_dir() -> PathBuf {
    match xdg_override("XDG_RUNTIME_DIR") {
        Some(d) => d.join("Recap"),
        None => data_dir().join("run"),
    }
}

/// `%ProgramData%\Recap\managed.toml`, then `%APPDATA%\Recap\managed.toml`: lowest
/// precedence first (settings › [`Managed`](crate::settings::Managed)).
///
/// Any user can create files in `%ProgramData%`, so that one counts only if an
/// administrator owns it.
pub fn managed_settings_files() -> Vec<PathBuf> {
    let machine = known_folder(&FOLDERID_ProgramData)
        .map(|d| d.join("Recap").join("managed.toml"))
        .filter(|f| f.exists())
        .filter(|f| {
            let trusted = administrator_owns(f);
            if !trusted {
                eprintln!(
                    "recap: ignored {}: an administrator does not own it",
                    f.display()
                );
            }
            trusted
        });
    machine
        .into_iter()
        .chain([config_dir().join("managed.toml")])
        .collect()
}

/// Whether the Administrators group or the system owns `path`.
fn administrator_owns(path: &Path) -> bool {
    let wide: Vec<u16> = path.as_os_str().encode_wide().chain([0]).collect();
    let mut owner = null_mut();
    let mut descriptor = null_mut();
    // SAFETY: `wide` is NUL-terminated; `owner` points into `descriptor`, which is freed
    // after its last use.
    unsafe {
        let result = GetNamedSecurityInfoW(
            wide.as_ptr(),
            SE_FILE_OBJECT,
            OWNER_SECURITY_INFORMATION,
            &mut owner,
            null_mut(),
            null_mut(),
            null_mut(),
            &mut descriptor,
        );
        if result != ERROR_SUCCESS {
            return false;
        }
        let trusted = [WinBuiltinAdministratorsSid, WinLocalSystemSid]
            .into_iter()
            .any(|sid| IsWellKnownSid(owner, sid) != 0);
        LocalFree(descriptor);
        trusted
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn known_folders_resolve() {
        for id in [
            &FOLDERID_Pictures,
            &FOLDERID_Videos,
            &FOLDERID_RoamingAppData,
            &FOLDERID_LocalAppData,
            &FOLDERID_ProgramData,
        ] {
            assert!(known_folder(id).is_some_and(|p| p.is_absolute()));
        }
        assert_eq!(known_folder(&GUID::from_u128(0)), None);
    }

    #[test]
    fn only_an_administrators_files_are_trusted() {
        let windows = std::env::var_os("SystemRoot").map(PathBuf::from).unwrap();
        // The system's own event log folder belongs to it; a missing file to nobody.
        assert!(administrator_owns(&windows.join("System32").join("config")));
        assert!(!administrator_owns(&windows.join("no such file")));
    }
}
