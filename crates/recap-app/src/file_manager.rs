//! "Show in folder" with the freedesktop file manager interface.

use std::path::Path;

/// Open the file manager with `path` selected (org.freedesktop.FileManager1), or at least
/// its folder.
pub fn show_in_folder(path: &Path) {
    let file_url = crate::bridge::quick_access::file_url(path);
    let dir = path.parent().unwrap_or(Path::new("/")).to_owned();
    std::thread::spawn(move || {
        let selected = std::process::Command::new("dbus-send")
            .args([
                "--session",
                "--print-reply",
                "--dest=org.freedesktop.FileManager1",
                "--type=method_call",
                "/org/freedesktop/FileManager1",
                "org.freedesktop.FileManager1.ShowItems",
                &format!("array:string:{file_url}"),
                "string:",
            ])
            .stdout(std::process::Stdio::null())
            .stderr(std::process::Stdio::null())
            .status()
            .is_ok_and(|s| s.success());
        if !selected {
            let _ = std::process::Command::new("xdg-open").arg(&dir).status();
        }
    });
}
