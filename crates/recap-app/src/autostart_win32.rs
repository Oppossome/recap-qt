//! Settings › General › Launch at login on Windows (docs/03-windows §07): the `Recap` value
//! under `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, set to `"…\recap.exe" daemon`.
//!
//! Task Manager turns startup apps off in a key of its own (`StartupApproved`), which Recap
//! never touches: if the user turned Recap off there, it stays off.
//!
//! As on Linux, a dev build writes nothing: the entry would outlive the build tree, and at
//! login run a binary without its Qt and FFmpeg folders on `PATH`. The installer leaves
//! [`MARKER`] beside `recap.exe`; without it, Recap only removes an entry this same build
//! wrote.

use std::path::Path;

use windows_sys::Win32::Foundation::{ERROR_FILE_NOT_FOUND, ERROR_SUCCESS};
use windows_sys::Win32::System::Registry::{
    HKEY, HKEY_CURRENT_USER, KEY_QUERY_VALUE, KEY_SET_VALUE, REG_OPTION_NON_VOLATILE, REG_SZ,
    RegCloseKey, RegCreateKeyExW, RegDeleteValueW, RegQueryValueExW, RegSetValueExW,
};

use crate::context;

const RUN: &str = r"Software\Microsoft\Windows\CurrentVersion\Run";
const VALUE: &str = "Recap";
/// The installer writes this file beside `recap.exe`.
const MARKER: &str = "installed.txt";

/// The command the entry runs.
pub fn command(exe: &Path) -> String {
    format!("\"{}\" daemon", exe.display())
}

/// Daemon start: apply the setting now and whenever it changes. A dev build only removes
/// its own entry (see the module docs).
pub fn follow() {
    let Ok(exe) = std::env::current_exe() else {
        return;
    };
    let ctx = context::get();
    let wanted = command(&exe);
    if !exe.with_file_name(MARKER).exists() {
        if read(RUN).ok().flatten().as_deref() == Some(wanted.as_str())
            && let Err(e) = remove(RUN)
        {
            eprintln!("recap: could not remove the dev build's login entry: {e}");
        }
        if ctx.settings.get().general.launch_at_login {
            eprintln!("recap: dev build: Launch at login is left to the installed Recap");
        }
        return;
    }
    let mut rx = ctx.settings.subscribe();
    ctx.runtime.spawn(async move {
        let mut applied = None;
        loop {
            let enabled = rx.borrow_and_update().general.launch_at_login;
            if applied != Some(enabled) {
                match apply(enabled, &wanted, RUN) {
                    Ok(()) => applied = Some(enabled),
                    Err(e) => eprintln!("recap: could not update Launch at login: {e}"),
                }
            }
            if rx.changed().await.is_err() {
                break;
            }
        }
    });
}

/// Make the `Recap` value under `HKCU\<key>` match `enabled`.
pub fn apply(enabled: bool, command: &str, key: &str) -> std::io::Result<()> {
    let current = read(key)?;
    match (enabled, current) {
        (true, Some(c)) if c == command => Ok(()),
        (true, _) => write(key, command),
        (false, Some(_)) => remove(key),
        (false, None) => Ok(()),
    }
}

/// An open key, closed on drop.
struct Key(HKEY);

impl Drop for Key {
    fn drop(&mut self) {
        unsafe { RegCloseKey(self.0) };
    }
}

fn open(key: &str) -> std::io::Result<Key> {
    let name = wide(key);
    let mut hkey: HKEY = std::ptr::null_mut();
    let status = unsafe {
        RegCreateKeyExW(
            HKEY_CURRENT_USER,
            name.as_ptr(),
            0,
            std::ptr::null(),
            REG_OPTION_NON_VOLATILE,
            KEY_QUERY_VALUE | KEY_SET_VALUE,
            std::ptr::null(),
            &mut hkey,
            std::ptr::null_mut(),
        )
    };
    check(status)?;
    Ok(Key(hkey))
}

fn read(key: &str) -> std::io::Result<Option<String>> {
    let key = open(key)?;
    let name = wide(VALUE);
    let mut kind = 0;
    let mut size = 0u32;
    let status = unsafe {
        RegQueryValueExW(
            key.0,
            name.as_ptr(),
            std::ptr::null(),
            &mut kind,
            std::ptr::null_mut(),
            &mut size,
        )
    };
    if status == ERROR_FILE_NOT_FOUND {
        return Ok(None);
    }
    check(status)?;
    let mut buf = vec![0u16; (size as usize).div_ceil(2)];
    let status = unsafe {
        RegQueryValueExW(
            key.0,
            name.as_ptr(),
            std::ptr::null(),
            &mut kind,
            buf.as_mut_ptr().cast(),
            &mut size,
        )
    };
    check(status)?;
    if kind != REG_SZ {
        // Not a string we could have written: replace it.
        return Ok(Some(String::new()));
    }
    buf.truncate(size as usize / 2);
    while buf.last() == Some(&0) {
        buf.pop();
    }
    Ok(Some(String::from_utf16_lossy(&buf)))
}

fn write(key: &str, command: &str) -> std::io::Result<()> {
    let key = open(key)?;
    let name = wide(VALUE);
    let data = wide(command);
    check(unsafe {
        RegSetValueExW(
            key.0,
            name.as_ptr(),
            0,
            REG_SZ,
            data.as_ptr().cast(),
            (data.len() * 2) as u32,
        )
    })
}

fn remove(key: &str) -> std::io::Result<()> {
    let key = open(key)?;
    let status = unsafe { RegDeleteValueW(key.0, wide(VALUE).as_ptr()) };
    if status == ERROR_FILE_NOT_FOUND {
        return Ok(());
    }
    check(status)
}

fn check(status: u32) -> std::io::Result<()> {
    if status == ERROR_SUCCESS {
        Ok(())
    } else {
        Err(std::io::Error::from_raw_os_error(status as i32))
    }
}

fn wide(s: &str) -> Vec<u16> {
    s.encode_utf16().chain(Some(0)).collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_command_quotes_the_path() {
        assert_eq!(
            command(Path::new(
                r"C:\Users\Zoë Two\AppData\Local\Programs\Recap\recap.exe"
            )),
            r#""C:\Users\Zoë Two\AppData\Local\Programs\Recap\recap.exe" daemon"#
        );
    }

    /// Writes a scratch key of its own under HKCU, never the real Run key, and removes it.
    #[test]
    fn apply_sets_and_removes_the_value() {
        use windows_sys::Win32::System::Registry::RegDeleteKeyW;
        let key = format!(r"Software\Recap-test-{}", std::process::id());
        let cmd = r#""C:\Programs\Recap\recap.exe" daemon"#;

        assert_eq!(read(&key).unwrap(), None);
        apply(true, cmd, &key).unwrap();
        assert_eq!(read(&key).unwrap().as_deref(), Some(cmd));
        // Already current: left as is. A moved install replaces it.
        apply(true, cmd, &key).unwrap();
        apply(true, "\"D:\\recap.exe\" daemon", &key).unwrap();
        assert_eq!(
            read(&key).unwrap().as_deref(),
            Some("\"D:\\recap.exe\" daemon")
        );
        apply(false, cmd, &key).unwrap();
        assert_eq!(read(&key).unwrap(), None);
        apply(false, cmd, &key).unwrap();

        // The scratch key has values only, so it goes in one call.
        let status = unsafe { RegDeleteKeyW(HKEY_CURRENT_USER, wide(&key).as_ptr()) };
        assert_eq!(status, ERROR_SUCCESS);
    }
}
