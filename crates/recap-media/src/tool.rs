//! Starting FFmpeg and ffprobe.

use std::ffi::OsStr;
use std::process::Command;

#[cfg(not(windows))]
pub(crate) fn command(program: impl AsRef<OsStr>) -> Command {
    Command::new(program)
}

/// Without a console window, which Windows would otherwise flash up for each run.
#[cfg(windows)]
pub(crate) fn command(program: impl AsRef<OsStr>) -> Command {
    use std::os::windows::process::CommandExt;
    const CREATE_NO_WINDOW: u32 = 0x0800_0000;
    let mut command = Command::new(program);
    command.creation_flags(CREATE_NO_WINDOW);
    command
}
