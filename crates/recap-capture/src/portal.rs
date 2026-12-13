//! Freeze through `org.freedesktop.portal.Screenshot` (non-interactive).
//!
//! Works on KDE, GNOME and Hyprland. KDE asks the user once whether Recap may take
//! screenshots and remembers the answer in the portal permission store.

use std::path::PathBuf;

use ashpd::desktop::ResponseError;
use ashpd::desktop::screenshot::Screenshot;
use recap_core::Frame;

use crate::{CaptureBackend, CaptureError, Frozen, ScreenLayout, split_desktop};

pub struct PortalBackend {
    runtime: tokio::runtime::Handle,
}

impl PortalBackend {
    pub fn new(runtime: tokio::runtime::Handle) -> Self {
        Self { runtime }
    }

    async fn request() -> Result<String, CaptureError> {
        let response = Screenshot::request()
            .interactive(false)
            .modal(false)
            .send()
            .await
            .and_then(|r| r.response());
        match response {
            Ok(shot) => Ok(shot.uri().as_str().to_owned()),
            Err(ashpd::Error::Response(ResponseError::Cancelled)) => Err(CaptureError::Denied),
            Err(e) => Err(CaptureError::Portal(e.to_string())),
        }
    }
}

impl CaptureBackend for PortalBackend {
    fn name(&self) -> &'static str {
        "portal"
    }

    fn freeze(&self, screens: &[ScreenLayout]) -> Result<Frozen, CaptureError> {
        if screens.is_empty() {
            return Err(CaptureError::NoScreens);
        }
        let uri = self.runtime.block_on(Self::request())?;
        let path = file_uri_to_path(&uri)
            .ok_or_else(|| CaptureError::Portal(format!("unexpected URI {uri}")))?;
        let bytes = std::fs::read(&path)?;
        // The portal wrote this file for us (GNOME even puts it in ~/Pictures); it is only a
        // hand-over, so don't leave it behind.
        let _ = std::fs::remove_file(&path);
        let image = Frame::from_png(&bytes)?;
        Ok(Frozen {
            desktop: split_desktop(&image, screens)?,
            windows: Vec::new(),
        })
    }

    fn screencast(
        &self,
        screens: &[ScreenLayout],
        options: crate::screencast::CastOptions,
    ) -> Result<Box<dyn crate::screencast::Screencast>, CaptureError> {
        crate::portal_cast::start(&self.runtime, screens, options)
    }
}

/// `file:///tmp/a%20b.png` → `/tmp/a b.png`.
fn file_uri_to_path(uri: &str) -> Option<PathBuf> {
    let rest = uri.strip_prefix("file://")?;
    // Optional host part: file://localhost/tmp/x
    let rest = rest.strip_prefix("localhost").unwrap_or(rest);
    if !rest.starts_with('/') {
        return None;
    }
    let mut out = Vec::with_capacity(rest.len());
    let b = rest.as_bytes();
    let mut i = 0;
    while i < b.len() {
        if b[i] == b'%' {
            let hex = std::str::from_utf8(b.get(i + 1..i + 3)?).ok()?;
            out.push(u8::from_str_radix(hex, 16).ok()?);
            i += 3;
        } else {
            out.push(b[i]);
            i += 1;
        }
    }
    use std::os::unix::ffi::OsStringExt;
    Some(PathBuf::from(std::ffi::OsString::from_vec(out)))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn decodes_file_uris() {
        assert_eq!(
            file_uri_to_path("file:///tmp/Screenshot%20from%202026.png"),
            Some(PathBuf::from("/tmp/Screenshot from 2026.png"))
        );
        assert_eq!(
            file_uri_to_path("file://localhost/a.png"),
            Some(PathBuf::from("/a.png"))
        );
        assert_eq!(file_uri_to_path("file:///x%41"), Some(PathBuf::from("/xA")));
        assert_eq!(file_uri_to_path("https://x/y.png"), None);
        assert_eq!(file_uri_to_path("file:///bad%zz"), None);
    }
}
