//! One resident process on Windows (docs/03-windows §03), in place of D-Bus.
//!
//! A named mutex, `Local\org.recap.Recap`, exists while Recap runs: the resident process
//! owns it until it exits. Two named events carry the only requests another launch can
//! make: `….open` (the Capture menu) and `….quit`. `Local\` names are separate for each
//! signed-in session. `RECAP_INSTANCE` replaces `org.recap.Recap` in the names, for tests.
//!
//! | Started as | Not running yet | Already running |
//! |---|---|---|
//! | `recap.exe` | Becomes the resident process, then opens the Capture menu | Asks it to open the Capture menu |
//! | `recap.exe daemon` (login) | Becomes the resident process | Exits |
//! | `recap.exe quit` (installer) | Exits | Asks it to quit and waits until it has |

use std::time::Duration;

use windows_sys::Win32::Foundation::{
    ERROR_ALREADY_EXISTS, GetLastError, HANDLE, WAIT_ABANDONED, WAIT_OBJECT_0, WAIT_TIMEOUT,
};
use windows_sys::Win32::System::Threading::{
    CreateEventW, CreateMutexW, EVENT_MODIFY_STATE, INFINITE, OpenEventW, OpenMutexW,
    SYNCHRONIZATION_SYNCHRONIZE, SetEvent, WaitForMultipleObjects, WaitForSingleObject,
};
use windows_sys::Win32::UI::WindowsAndMessaging::{ASFW_ANY, AllowSetForegroundWindow};

use crate::bridge::daemon::deliver;
use crate::command::{Command, Sent};

/// How long `quit` waits for the resident process to be gone.
const QUIT_TIMEOUT: Duration = Duration::from_secs(15);

/// `Local\org.recap.Recap`, with `suffix` (`.open`, `.quit`) appended, as UTF-16.
fn name(suffix: &str) -> Vec<u16> {
    let base = std::env::var("RECAP_INSTANCE")
        .ok()
        .filter(|s| !s.is_empty())
        .unwrap_or_else(|| crate::APP_ID.to_owned());
    format!("Local\\{base}{suffix}")
        .encode_utf16()
        .chain([0])
        .collect()
}

fn last_error(what: &str) -> String {
    format!("{what}: {}", std::io::Error::last_os_error())
}

/// Become the resident process: fails if one is running. Afterwards a thread waits for
/// requests from other launches and [`deliver`]s them; those that arrive before QML is up
/// wait there.
pub fn serve(_runtime: &tokio::runtime::Runtime) -> Result<(), String> {
    // SAFETY: plain kernel object calls with NUL-terminated names. The handles stay open
    // for the life of the process: the mutex marks it as the resident one, and the thread
    // waits on the events forever.
    unsafe {
        // The events before the mutex: once the mutex says Recap runs, they exist.
        let event = |suffix| {
            let e = CreateEventW(std::ptr::null(), 0, 0, name(suffix).as_ptr());
            if e.is_null() {
                Err(last_error("could not create Recap's events"))
            } else {
                Ok(e)
            }
        };
        let events = [event(".open")?, event(".quit")?];
        // Owned by this (the main) thread until the process ends, so a `quit` waiting on it
        // wakes then.
        let mutex = CreateMutexW(std::ptr::null(), 1, name("").as_ptr());
        if mutex.is_null() {
            return Err(last_error("could not create Recap's mutex"));
        }
        if GetLastError() == ERROR_ALREADY_EXISTS {
            return Err("Recap is already running".into());
        }
        let events = events.map(|e| e as usize);
        std::thread::Builder::new()
            .name("recap-instance".into())
            .spawn(move || wait_for_requests(events.map(|e| e as HANDLE)))
            .map_err(|e| e.to_string())?;
    }
    Ok(())
}

fn wait_for_requests(events: [HANDLE; 2]) {
    loop {
        // SAFETY: two valid event handles, never closed.
        let woken = unsafe { WaitForMultipleObjects(2, events.as_ptr(), 0, INFINITE) };
        match woken.wrapping_sub(WAIT_OBJECT_0) {
            0 => deliver(Command::Capture(None)),
            1 => deliver(Command::Quit),
            _ => {
                eprintln!("recap: {}", last_error("waiting for requests failed"));
                return;
            }
        }
    }
}

/// Hand `cmd` to the resident process, or say that this one should become it.
pub fn send(cmd: &Command) -> Result<Sent, String> {
    if !matches!(cmd, Command::Capture(None) | Command::Quit) {
        return Err("on Windows, Recap has no commands: use the tray icon or a shortcut".into());
    }
    // SAFETY: plain kernel object calls with NUL-terminated names; the handles are
    // closed when the process exits, which this one does right after.
    unsafe {
        let mutex = OpenMutexW(SYNCHRONIZATION_SYNCHRONIZE, 0, name("").as_ptr());
        if mutex.is_null() {
            return Ok(match cmd {
                Command::Quit => Sent::Delivered,
                _ => Sent::RunHere,
            });
        }
        let suffix = match cmd {
            Command::Quit => ".quit",
            _ => ".open",
        };
        let event = OpenEventW(EVENT_MODIFY_STATE, 0, name(suffix).as_ptr());
        if event.is_null() {
            return Err(last_error("could not reach Recap"));
        }
        if *cmd != Command::Quit {
            // This launch came from the user (the Start menu), so it may bring a window
            // to the front; let the resident process use that for the Capture menu.
            AllowSetForegroundWindow(ASFW_ANY);
        }
        if SetEvent(event) == 0 {
            return Err(last_error("could not reach Recap"));
        }
        if *cmd == Command::Quit {
            // The mutex comes free when the resident process has exited.
            match WaitForSingleObject(mutex, QUIT_TIMEOUT.as_millis() as u32) {
                WAIT_OBJECT_0 | WAIT_ABANDONED => {}
                WAIT_TIMEOUT => return Err("Recap did not quit".into()),
                _ => return Err(last_error("waiting for Recap to quit failed")),
            }
        }
    }
    Ok(Sent::Delivered)
}
