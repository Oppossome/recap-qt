//! Freeze through KWin's own `org.kde.KWin.ScreenShot2` (KDE only).
//!
//! The KDE portal calls this same interface, then encodes a PNG that we decode again. Asking
//! KWin directly hands us raw pixels over a pipe, one image per screen at its own resolution.
//!
//! KWin only answers clients whose installed `.desktop` file lists the interface in
//! `X-KDE-DBUS-Restricted-Interfaces` and whose `Exec` resolves to the running binary. A dev
//! build, a sandbox or an older KWin is refused; then this backend hands every freeze to the
//! portal for the rest of the session.

use std::collections::HashMap;
use std::io::Read;
use std::sync::atomic::{AtomicBool, Ordering};

use recap_core::{Frame, FrozenDesktop, FrozenScreen, Output, PxRect, PxSize, Scale};

use crate::portal::PortalBackend;
use crate::{CaptureBackend, CaptureError, Frozen, ScreenLayout};

#[zbus::proxy(
    interface = "org.kde.KWin.ScreenShot2",
    default_service = "org.kde.KWin",
    default_path = "/org/kde/KWin/ScreenShot2"
)]
trait ScreenShot2 {
    fn capture_screen(
        &self,
        name: &str,
        options: HashMap<&str, zbus::Variant<'_>>,
        pipe: zbus::OwnedFd,
    ) -> zbus::Result<HashMap<String, zbus::OwnedVariant>>;
}

/// A grab takes about one frame; this long means KWin is stuck.
const TIMEOUT: std::time::Duration = std::time::Duration::from_secs(3);

pub struct KwinBackend {
    runtime: tokio::runtime::Handle,
    portal: PortalBackend,
    proxy: tokio::sync::OnceCell<ScreenShot2Proxy<'static>>,
    /// Set once KWin refuses us; every later freeze goes straight to the portal.
    refused: AtomicBool,
}

impl KwinBackend {
    pub fn new(runtime: tokio::runtime::Handle) -> Self {
        Self {
            portal: PortalBackend::new(runtime.clone()),
            runtime,
            proxy: tokio::sync::OnceCell::new(),
            refused: AtomicBool::new(false),
        }
    }

    async fn proxy(&self) -> zbus::Result<&ScreenShot2Proxy<'static>> {
        self.proxy
            .get_or_try_init(|| async {
                let conn = zbus::Connection::session().await?;
                ScreenShot2Proxy::new(&conn).await
            })
            .await
    }

    async fn freeze_all(&self, screens: &[ScreenLayout]) -> Result<FrozenDesktop, KwinError> {
        let proxy = self.proxy().await?;
        // All screens at once, so they are as close to the same instant as KWin allows.
        let tasks: Vec<_> = screens
            .iter()
            .map(|s| tokio::spawn(grab(proxy.clone(), s.name.clone())))
            .collect();
        let mut shots = Vec::with_capacity(tasks.len());
        for task in tasks {
            let shot = task
                .await
                .map_err(|e| KwinError::Failed(format!("capture task: {e}")))??;
            shots.push(shot);
        }
        place(screens, shots).map_err(|e| KwinError::Failed(e.to_string()))
    }
}

impl CaptureBackend for KwinBackend {
    fn name(&self) -> &'static str {
        "kwin"
    }

    fn freeze(&self, screens: &[ScreenLayout]) -> Result<Frozen, CaptureError> {
        if screens.is_empty() {
            return Err(CaptureError::NoScreens);
        }
        if !self.refused.load(Ordering::Relaxed) {
            let attempt = self.runtime.block_on(async {
                tokio::time::timeout(TIMEOUT, self.freeze_all(screens))
                    .await
                    .unwrap_or_else(|_| Err(KwinError::Failed("timed out".into())))
            });
            match attempt {
                Ok(desktop) => {
                    return Ok(Frozen {
                        desktop,
                        windows: Vec::new(),
                    });
                }
                Err(KwinError::Refused(why)) => {
                    eprintln!("recap: KWin screenshots unavailable ({why}); using the portal");
                    self.refused.store(true, Ordering::Relaxed);
                }
                Err(KwinError::Failed(why)) => {
                    eprintln!("recap: KWin screenshot failed ({why}); using the portal");
                }
            }
        }
        self.portal.freeze(screens)
    }

    fn screencast(
        &self,
        screens: &[ScreenLayout],
        options: crate::screencast::CastOptions,
    ) -> Result<Box<dyn crate::screencast::Screencast>, CaptureError> {
        self.portal.screencast(screens, options)
    }
}

#[derive(Debug)]
enum KwinError {
    /// KWin will not serve us at all this session.
    Refused(String),
    /// This attempt went wrong; the next may work.
    Failed(String),
}

impl From<zbus::Error> for KwinError {
    fn from(e: zbus::Error) -> Self {
        let refused = match &e {
            zbus::Error::MethodError(name, _, _) => {
                name.as_str() == "org.kde.KWin.ScreenShot2.Error.NoAuthorized"
            }
            zbus::Error::FDO(e) => matches!(
                **e,
                zbus::fdo::Error::ServiceUnknown(_)
                    | zbus::fdo::Error::UnknownMethod(_)
                    | zbus::fdo::Error::UnknownObject(_)
                    | zbus::fdo::Error::UnknownInterface(_)
                    | zbus::fdo::Error::AccessDenied(_)
            ),
            zbus::Error::InterfaceNotFound | zbus::Error::Unsupported => true,
            _ => false,
        };
        if refused {
            KwinError::Refused(e.to_string())
        } else {
            KwinError::Failed(e.to_string())
        }
    }
}

/// The raw image KWin wrote for one screen.
struct Shot {
    width: u32,
    height: u32,
    stride: usize,
    format: u32,
    bytes: Vec<u8>,
}

async fn grab(proxy: ScreenShot2Proxy<'static>, screen: String) -> Result<Shot, KwinError> {
    let fail = |e: std::io::Error| KwinError::Failed(e.to_string());
    let (mut rx, tx) = std::io::pipe().map_err(fail)?;
    // KWin replies first and writes afterwards; a full pipe would stall it, so drain the
    // pipe while the call runs. Our copy of the write end goes with the message, so the
    // read ends at EOF once KWin closes its own.
    let reader = tokio::task::spawn_blocking(move || {
        let mut buf = Vec::new();
        rx.read_to_end(&mut buf).map(|_| buf)
    });
    let options = HashMap::from([
        ("native-resolution", zbus::Variant::from(true)),
        ("include-cursor", zbus::Variant::from(false)),
    ]);
    let reply = proxy
        .capture_screen(&screen, options, std::os::fd::OwnedFd::from(tx).into())
        .await;
    let bytes = reader
        .await
        .map_err(|e| KwinError::Failed(format!("pipe reader: {e}")))?
        .map_err(fail)?;
    let reply = reply?;

    let get = |key: &str| {
        reply
            .get(key)
            .and_then(|v| u32::try_from(&**v).ok())
            .ok_or_else(|| KwinError::Failed(format!("reply has no {key}")))
    };
    if reply
        .get("type")
        .and_then(|v| String::try_from(&**v).ok())
        .is_some_and(|t| t != "raw")
    {
        return Err(KwinError::Failed("reply is not a raw image".into()));
    }
    Ok(Shot {
        width: get("width")?,
        height: get("height")?,
        stride: get("stride")? as usize,
        format: get("format")?,
        bytes,
    })
}

/// `QImage::Format` values KWin hands out for screen contents.
mod qimage {
    pub const RGB32: u32 = 4;
    pub const ARGB32: u32 = 5;
    pub const ARGB32_PREMULTIPLIED: u32 = 6;
    pub const RGBX8888: u32 = 16;
    pub const RGBA8888: u32 = 17;
    pub const RGBA8888_PREMULTIPLIED: u32 = 18;
}

/// Packed RGBA8 from one of KWin's 32-bit formats.
///
/// Screens are opaque, so premultiplied and straight alpha read the same and alpha is
/// forced to 255. The `(A)RGB32` formats are native-endian words: B, G, R, A in memory.
fn to_rgba(shot: &Shot) -> Result<Frame, CaptureError> {
    let bad = |why: String| CaptureError::Portal(format!("KWin image: {why}"));
    let bgr = match shot.format {
        qimage::RGB32 | qimage::ARGB32 | qimage::ARGB32_PREMULTIPLIED => {
            cfg!(target_endian = "little")
        }
        qimage::RGBX8888 | qimage::RGBA8888 | qimage::RGBA8888_PREMULTIPLIED => false,
        other => return Err(bad(format!("unsupported QImage format {other}"))),
    };
    let row = shot.width as usize * 4;
    let rows = shot.height as usize;
    let needed = shot.stride * rows.saturating_sub(1) + row;
    if shot.stride < row || shot.bytes.len() < needed {
        return Err(bad(format!(
            "{} bytes for {}×{} with stride {}",
            shot.bytes.len(),
            shot.width,
            shot.height,
            shot.stride
        )));
    }
    let mut out = Vec::with_capacity(row * rows);
    for y in 0..rows {
        let src = &shot.bytes[y * shot.stride..][..row];
        out.extend(src.as_chunks::<4>().0.iter().flat_map(|p| {
            if bgr {
                [p[2], p[1], p[0], 255]
            } else {
                [p[0], p[1], p[2], 255]
            }
        }));
    }
    Frame::new(PxSize::new(shot.width, shot.height), out).map_err(|e| bad(e.to_string()))
}

/// Lay the screens out in global device pixels the way the portal's single image would:
/// logical offsets times the largest scale. Each screen keeps its own resolution, so a
/// lower-DPI screen leaves a gap after it rather than being upscaled.
fn place(screens: &[ScreenLayout], shots: Vec<Shot>) -> Result<FrozenDesktop, CaptureError> {
    let x0 = screens.iter().map(|s| s.logical.x).min().unwrap_or(0);
    let y0 = screens.iter().map(|s| s.logical.y).min().unwrap_or(0);
    let k = shots
        .iter()
        .zip(screens)
        .map(|(shot, s)| shot.width as f64 / s.logical.width.max(1) as f64)
        .fold(1.0, f64::max);
    let screens = screens
        .iter()
        .zip(shots)
        .map(|(s, shot)| {
            let frame = to_rgba(&shot)?;
            let x = ((s.logical.x - x0) as f64 * k).round() as i32;
            let y = ((s.logical.y - y0) as f64 * k).round() as i32;
            Ok(FrozenScreen {
                output: Output {
                    name: s.name.clone(),
                    geometry: PxRect::from_origin_size(
                        recap_core::PxPoint::new(x, y),
                        frame.size(),
                    ),
                    scale: Scale(frame.width() as f64 / s.logical.width.max(1) as f64),
                },
                frame,
            })
        })
        .collect::<Result<_, CaptureError>>()?;
    Ok(FrozenDesktop { screens })
}

#[cfg(test)]
mod tests {
    use super::*;
    use recap_core::PxPoint;

    fn shot(width: u32, height: u32, stride: usize, format: u32, px: [u8; 4]) -> Shot {
        let mut bytes = vec![0xEE; stride * height as usize];
        for y in 0..height as usize {
            for x in 0..width as usize {
                bytes[y * stride + x * 4..][..4].copy_from_slice(&px);
            }
        }
        Shot {
            width,
            height,
            stride,
            format,
            bytes,
        }
    }

    fn layout(name: &str, x: i32, y: i32, w: u32, h: u32, scale: f64) -> ScreenLayout {
        ScreenLayout {
            name: name.into(),
            logical: PxRect::new(x, y, w, h),
            scale: Scale(scale),
        }
    }

    #[test]
    fn argb32_is_swizzled_and_padding_dropped() {
        // B, G, R, A in memory; 3 px wide with 4 bytes of row padding.
        let f = to_rgba(&shot(
            3,
            2,
            16,
            qimage::ARGB32_PREMULTIPLIED,
            [10, 20, 30, 0],
        ))
        .unwrap();
        assert_eq!(f.size(), PxSize::new(3, 2));
        assert_eq!(f.pixel(PxPoint::new(2, 1)), Some([30, 20, 10, 255]));
    }

    #[test]
    fn rgba8888_is_copied() {
        let f = to_rgba(&shot(2, 2, 8, qimage::RGBA8888, [10, 20, 30, 40])).unwrap();
        assert_eq!(f.pixel(PxPoint::new(1, 1)), Some([10, 20, 30, 255]));
    }

    #[test]
    fn short_or_unknown_images_are_rejected() {
        let mut s = shot(4, 4, 16, qimage::RGBA8888, [0; 4]);
        s.bytes.truncate(60);
        assert!(to_rgba(&s).is_err());
        assert!(to_rgba(&shot(1, 1, 8, 99, [0; 4])).is_err());
    }

    #[test]
    fn mixed_dpi_screens_keep_their_own_resolution() {
        // A 2× screen on the left, a 1× screen to its right.
        let screens = [
            layout("A", 0, 0, 100, 50, 2.0),
            layout("B", 100, 0, 100, 50, 1.0),
        ];
        let shots = vec![
            shot(200, 100, 800, qimage::RGB32, [0; 4]),
            shot(100, 50, 400, qimage::RGB32, [0; 4]),
        ];
        let d = place(&screens, shots).unwrap();
        assert_eq!(d.screens[0].output.geometry, PxRect::new(0, 0, 200, 100));
        assert_eq!(d.screens[1].output.geometry, PxRect::new(200, 0, 100, 50));
        assert_eq!(d.screens[1].output.scale, Scale(1.0));
    }
}
