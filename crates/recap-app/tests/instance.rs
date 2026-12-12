//! One resident Recap on Windows (docs/03-windows §03), end to end: a real `recap daemon`
//! under a private instance name, a second one refused, `quit` ending it.
//!
//! Isolation: `RECAP_INSTANCE` gives the daemon names of its own, scratch XDG dirs keep its
//! settings and history apart, and it runs offscreen with the test capture backend. Its
//! settings turn the tray icon and every shortcut off, so it shows nothing and holds no keys.

#![cfg(windows)]

use std::path::Path;
use std::process::{Child, Command, Stdio};
use std::time::{Duration, Instant};

use windows_sys::Win32::Foundation::CloseHandle;
use windows_sys::Win32::System::Threading::{OpenMutexW, SYNCHRONIZATION_SYNCHRONIZE};

/// Kills the process when the test ends, passed or not.
struct Reap(Child);

impl Drop for Reap {
    fn drop(&mut self) {
        let _ = self.0.kill();
        let _ = self.0.wait();
    }
}

fn recap(home: &Path, instance: &str, args: &[&str]) -> Command {
    let mut cmd = Command::new(env!("CARGO_BIN_EXE_recap"));
    cmd.args(args)
        .env("XDG_CONFIG_HOME", home.join("config"))
        .env("XDG_DATA_HOME", home.join("data"))
        .env("RECAP_INSTANCE", instance)
        .env("QT_QPA_PLATFORM", "offscreen")
        .env("QT_QUICK_BACKEND", "software")
        .env("RECAP_BACKEND", "test")
        .env("RECAP_AUDIO", "silent")
        .stdin(Stdio::null())
        .stdout(Stdio::null())
        .stderr(Stdio::null());
    cmd
}

/// The resident process holds the mutex `Local\<instance>`.
fn running(instance: &str) -> bool {
    let name: Vec<u16> = format!("Local\\{instance}")
        .encode_utf16()
        .chain([0])
        .collect();
    // SAFETY: a NUL-terminated name; the handle is closed at once.
    unsafe {
        let mutex = OpenMutexW(SYNCHRONIZATION_SYNCHRONIZE, 0, name.as_ptr());
        if mutex.is_null() {
            return false;
        }
        CloseHandle(mutex);
    }
    true
}

fn wait_until(what: &str, deadline: Duration, mut done: impl FnMut() -> bool) {
    let start = Instant::now();
    while !done() {
        assert!(start.elapsed() < deadline, "timed out: {what}");
        std::thread::sleep(Duration::from_millis(100));
    }
}

#[test]
fn one_resident_daemon_that_quit_ends() {
    let home = tempfile::tempdir().unwrap();
    let config = home.path().join("config").join("Recap");
    std::fs::create_dir_all(&config).unwrap();
    let mut settings = String::from("[general]\ntray_icon = false\n\n[shortcuts]\n");
    for action in [
        "capture_menu",
        "screenshot",
        "record",
        "grab_text",
        "pick_colour",
        "history",
    ] {
        settings.push_str(&format!("{action} = \"\"\n"));
    }
    std::fs::write(config.join("settings.toml"), settings).unwrap();
    let instance = format!("recap-test-instance-{}", std::process::id());
    assert!(!running(&instance));

    // Nothing to quit yet: done at once.
    let quit = recap(home.path(), &instance, &["quit"]).status().unwrap();
    assert!(quit.success());

    let mut daemon = Reap(recap(home.path(), &instance, &["daemon"]).spawn().unwrap());
    // A cold debug build with Defender scanning Qt's DLLs can take a while.
    wait_until("the daemon to start", Duration::from_secs(60), || {
        running(&instance)
    });

    let second = recap(home.path(), &instance, &["daemon"]).status().unwrap();
    assert!(!second.success(), "a second daemon is refused");
    assert!(
        daemon.0.try_wait().unwrap().is_none(),
        "the first one runs on"
    );

    // Only the Capture menu and quit reach a running Recap.
    let other = recap(home.path(), &instance, &["settings"])
        .status()
        .unwrap();
    assert!(!other.success());

    let quit = recap(home.path(), &instance, &["quit"]).status().unwrap();
    assert!(quit.success(), "quit waits until the daemon has gone");
    wait_until("the daemon to exit", Duration::from_secs(10), || {
        daemon.0.try_wait().unwrap().is_some()
    });
    assert!(!running(&instance));
}
