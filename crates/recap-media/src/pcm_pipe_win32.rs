//! The pipes that carry raw audio into FFmpeg: named pipes on Windows, which FFmpeg opens by
//! path like files.

use std::fs::File;
use std::io;
use std::os::windows::io::{AsRawHandle, FromRawHandle, OwnedHandle};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU32, Ordering};

use windows_sys::Win32::Foundation::{ERROR_PIPE_CONNECTED, INVALID_HANDLE_VALUE};
use windows_sys::Win32::Storage::FileSystem::{
    FILE_FLAG_FIRST_PIPE_INSTANCE, PIPE_ACCESS_OUTBOUND,
};
use windows_sys::Win32::System::Pipes::{
    ConnectNamedPipe, CreateNamedPipeW, PIPE_REJECT_REMOTE_CLIENTS, PIPE_TYPE_BYTE, PIPE_WAIT,
};

const BUFFER_BYTES: u32 = 1 << 20;

/// The pipes of one FFmpeg run.
pub struct PcmPipes {
    prefix: String,
    paths: Vec<PathBuf>,
}

/// The writing end of one pipe, before FFmpeg has opened the other.
pub struct PcmPipe {
    path: PathBuf,
    handle: OwnedHandle,
}

impl PcmPipes {
    pub fn new() -> io::Result<Self> {
        static N: AtomicU32 = AtomicU32::new(0);
        Ok(Self {
            prefix: format!(
                r"\\.\pipe\recap-rec-{}-{}",
                std::process::id(),
                N.fetch_add(1, Ordering::Relaxed)
            ),
            paths: Vec::new(),
        })
    }

    pub fn create(&mut self, name: &str) -> io::Result<PcmPipe> {
        let path = format!("{}-{name}", self.prefix);
        let wide: Vec<u16> = path.encode_utf16().chain([0]).collect();
        // SAFETY: `wide` is NUL-terminated. The handle is checked, then owned.
        let handle = unsafe {
            let handle = CreateNamedPipeW(
                wide.as_ptr(),
                // First instance: fail rather than share a name another process took.
                PIPE_ACCESS_OUTBOUND | FILE_FLAG_FIRST_PIPE_INSTANCE,
                PIPE_TYPE_BYTE | PIPE_WAIT | PIPE_REJECT_REMOTE_CLIENTS,
                1,
                BUFFER_BYTES,
                0,
                0,
                std::ptr::null(),
            );
            if handle == INVALID_HANDLE_VALUE {
                return Err(io::Error::last_os_error());
            }
            OwnedHandle::from_raw_handle(handle)
        };
        let path = PathBuf::from(path);
        self.paths.push(path.clone());
        Ok(PcmPipe { path, handle })
    }

    /// Let go of writers still waiting for FFmpeg to open its end, by opening it ourselves.
    pub fn release(&self) {
        for path in &self.paths {
            let _ = File::open(path);
        }
    }
}

impl PcmPipe {
    /// What FFmpeg opens.
    pub fn path(&self) -> &Path {
        &self.path
    }

    /// Wait for FFmpeg to open its end.
    pub fn connect(self) -> io::Result<File> {
        // SAFETY: our own pipe handle, opened for blocking use.
        if unsafe { ConnectNamedPipe(self.handle.as_raw_handle(), std::ptr::null_mut()) } == 0 {
            let e = io::Error::last_os_error();
            // FFmpeg was faster.
            if e.raw_os_error() != Some(ERROR_PIPE_CONNECTED as i32) {
                return Err(e);
            }
        }
        Ok(File::from(self.handle))
    }
}
