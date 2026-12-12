//! The pipes that carry raw audio into FFmpeg: FIFOs on Linux.

use std::fs::File;
use std::io;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU32, Ordering};

/// The pipes of one FFmpeg run, in a directory of their own that goes with this value.
pub struct PcmPipes {
    dir: PathBuf,
}

/// The writing end of one pipe, before FFmpeg has opened the other.
pub struct PcmPipe {
    path: PathBuf,
}

impl PcmPipes {
    pub fn new() -> io::Result<Self> {
        static N: AtomicU32 = AtomicU32::new(0);
        let dir = recap_core::naming::runtime_dir()
            .join("recording")
            .join(format!(
                "{}-{}",
                std::process::id(),
                N.fetch_add(1, Ordering::Relaxed)
            ));
        std::fs::create_dir_all(&dir)?;
        Ok(Self { dir })
    }

    pub fn create(&mut self, name: &str) -> io::Result<PcmPipe> {
        let path = self.dir.join(format!("{name}.pcm"));
        mkfifo(&path)?;
        Ok(PcmPipe { path })
    }

    /// Let go of writers still waiting for FFmpeg to open its end, by opening it ourselves.
    pub fn release(&self) {
        use std::os::unix::fs::OpenOptionsExt;
        for entry in std::fs::read_dir(&self.dir).into_iter().flatten().flatten() {
            let _ = std::fs::OpenOptions::new()
                .read(true)
                .custom_flags(libc::O_NONBLOCK)
                .open(entry.path());
        }
    }
}

impl Drop for PcmPipes {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.dir);
    }
}

impl PcmPipe {
    /// What FFmpeg opens.
    pub fn path(&self) -> &Path {
        &self.path
    }

    /// Wait for FFmpeg to open its end.
    pub fn connect(self) -> io::Result<File> {
        std::fs::OpenOptions::new().write(true).open(&self.path)
    }
}

fn mkfifo(path: &Path) -> io::Result<()> {
    use std::os::unix::ffi::OsStrExt;
    let _ = std::fs::remove_file(path);
    let c = std::ffi::CString::new(path.as_os_str().as_bytes())
        .map_err(|e| io::Error::new(io::ErrorKind::InvalidInput, e))?;
    // SAFETY: a valid NUL-terminated path.
    if unsafe { libc::mkfifo(c.as_ptr(), 0o600) } != 0 {
        return Err(io::Error::last_os_error());
    }
    Ok(())
}
