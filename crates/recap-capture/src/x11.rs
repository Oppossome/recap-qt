//! X11 sessions (architecture §04 › X11): the root window is read directly, so there is no
//! portal and no permission dialog.
//!
//! - **Freeze:** one MIT-SHM `GetImage` of the root window (plain `GetImage` where SHM is
//!   missing, e.g. over SSH), cut per monitor with the RandR monitor rects. Device pixels
//!   are X pixels.
//! - **Windows:** EWMH `_NET_CLIENT_LIST_STACKING`, so snapping works under any modern
//!   window manager. Listed during the freeze, in root (device) coordinates.
//! - **Screencast:** each frame the recorder asks for is grabbed right then (MIT-SHM, just
//!   the recorded region), with the cursor from XFixes drawn in, as the portal stream has it.
//!   Scrolling capture leaves the cursor out and turns the wheel through XTest.
//!
//! [`set_shape`] shapes Recap's own windows: on X11, `QWindow::setMask` clips what is drawn
//! too, not only where clicks land. Without a compositing manager ([`compositing`]) the
//! recording overlay is cut down to what it draws.

use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex, OnceLock};

use recap_core::{FrozenDesktop, PxPoint, PxRect, PxSize};
use x11rb::connection::{Connection, RequestConnection};
use x11rb::protocol::randr::ConnectionExt as _;
use x11rb::protocol::shape::{self, ConnectionExt as _};
use x11rb::protocol::shm::{self, ConnectionExt as _};
use x11rb::protocol::xfixes::ConnectionExt as _;
use x11rb::protocol::xproto::{
    self, Atom, AtomEnum, ConnectionExt as _, ImageFormat, ImageOrder, MapState, Window,
};
use x11rb::protocol::xtest::ConnectionExt as _;
use x11rb::rust_connection::RustConnection;

use crate::screencast::{
    AutoScroll, CastOptions, Crop, CropSink, PixelFormat, Screencast, VideoFrame,
};
use crate::{CaptureBackend, CaptureError, Frozen, ScreenLayout, WindowInfo};
use recap_core::sync::MutexExt;

/// Whether Qt runs on X11 here ([`crate::qt_platform`]). Xwayland is never used for
/// capture, and an offscreen run (tests) never touches the X server.
pub fn is_session() -> bool {
    crate::qt_platform() == crate::QtPlatform::X11
}

x11rb::atom_manager! {
    Atoms: AtomsCookie {
        _NET_CLIENT_LIST_STACKING,
        _NET_CLIENT_LIST,
        _NET_CURRENT_DESKTOP,
        _NET_WM_DESKTOP,
        _NET_WM_STATE,
        _NET_WM_STATE_HIDDEN,
        _NET_WM_WINDOW_TYPE,
        _NET_WM_WINDOW_TYPE_DOCK,
        _NET_WM_WINDOW_TYPE_DESKTOP,
        _NET_FRAME_EXTENTS,
        _NET_WM_NAME,
        UTF8_STRING,
    }
}

fn x11_err(e: impl std::fmt::Display) -> CaptureError {
    CaptureError::X11(e.to_string())
}

/// A shared-memory segment the X server writes images into.
struct Shm {
    seg: shm::Seg,
    addr: *mut u8,
    size: usize,
}

// The segment is only touched while its mutex is held.
unsafe impl Send for Shm {}

impl Shm {
    fn new(conn: &RustConnection, size: usize) -> Result<Self, String> {
        // SAFETY: plain SysV shared memory calls; every failure path undoes what was done.
        unsafe {
            let id = libc::shmget(libc::IPC_PRIVATE, size, libc::IPC_CREAT | 0o600);
            if id < 0 {
                return Err(format!("shmget: {}", std::io::Error::last_os_error()));
            }
            let addr = libc::shmat(id, std::ptr::null(), 0);
            if addr as isize == -1 {
                let e = std::io::Error::last_os_error();
                libc::shmctl(id, libc::IPC_RMID, std::ptr::null_mut());
                return Err(format!("shmat: {e}"));
            }
            let attached = conn
                .generate_id()
                .map_err(|e| e.to_string())
                .and_then(|seg| {
                    conn.shm_attach(seg, id as u32, false)
                        .map_err(|e| e.to_string())?
                        .check()
                        .map_err(|e| e.to_string())?;
                    Ok(seg)
                });
            // Freed once both sides detach, even if Recap crashes.
            libc::shmctl(id, libc::IPC_RMID, std::ptr::null_mut());
            match attached {
                Ok(seg) => Ok(Self {
                    seg,
                    addr: addr.cast(),
                    size,
                }),
                Err(e) => {
                    libc::shmdt(addr);
                    Err(e)
                }
            }
        }
    }

    fn release(self, conn: &RustConnection) {
        let _ = conn.shm_detach(self.seg);
        let _ = conn.flush();
        // SAFETY: attached in `new`, detached once here.
        unsafe { libc::shmdt(self.addr.cast()) };
    }
}

/// One connection to the X server, shared by the backend and its screencasts.
struct Display {
    conn: RustConnection,
    root: Window,
    atoms: Atoms,
    /// MIT-SHM works on this display (not over SSH, not without `--share=ipc`).
    shm_ok: AtomicBool,
    shm: Mutex<Option<Shm>>,
    xfixes: bool,
    randr: bool,
    /// XTest: Auto-scroll can turn the wheel.
    xtest: bool,
}

impl Display {
    fn connect() -> Result<Self, String> {
        let (conn, screen) = RustConnection::connect(None).map_err(|e| e.to_string())?;
        let setup = conn.setup();
        let root_screen = &setup.roots[screen];
        let root = root_screen.root;
        // Recap reads 32-bit little-endian pixels (BGRx in memory): every desktop today.
        let bpp = setup
            .pixmap_formats
            .iter()
            .find(|f| f.depth == root_screen.root_depth)
            .map(|f| f.bits_per_pixel);
        if bpp != Some(32) || setup.image_byte_order != ImageOrder::LSB_FIRST {
            return Err(format!(
                "unsupported pixel format (depth {}, {bpp:?} bpp)",
                root_screen.root_depth
            ));
        }
        let atoms = Atoms::new(&conn)
            .map_err(|e| e.to_string())?
            .reply()
            .map_err(|e| e.to_string())?;
        let has = |name| conn.extension_information(name).ok().flatten().is_some();
        let shm = has(shm::X11_EXTENSION_NAME);
        let xfixes = has(x11rb::protocol::xfixes::X11_EXTENSION_NAME)
            && conn
                .xfixes_query_version(4, 0)
                .ok()
                .and_then(|c| c.reply().ok())
                .is_some();
        let randr = has(x11rb::protocol::randr::X11_EXTENSION_NAME)
            && conn
                .randr_query_version(1, 5)
                .ok()
                .and_then(|c| c.reply().ok())
                .is_some_and(|v| (v.major_version, v.minor_version) >= (1, 5));
        let xtest = has(x11rb::protocol::xtest::X11_EXTENSION_NAME)
            && conn
                .xtest_get_version(2, 2)
                .ok()
                .and_then(|c| c.reply().ok())
                .is_some();
        Ok(Self {
            conn,
            root,
            atoms,
            shm_ok: AtomicBool::new(shm),
            shm: Mutex::new(None),
            xfixes,
            randr,
            xtest,
        })
    }

    fn root_rect(&self) -> Result<PxRect, CaptureError> {
        let g = self
            .conn
            .get_geometry(self.root)
            .map_err(x11_err)?
            .reply()
            .map_err(x11_err)?;
        Ok(PxRect::new(0, 0, g.width.into(), g.height.into()))
    }

    /// Read `rect` of the root window (inside it) and hand its BGRx pixels, packed rows of
    /// `rect.width * 4` bytes, to `f`. `keep`: keep the shared-memory segment for the next
    /// grab of this size (recording); otherwise it goes, so a root-sized one from a freeze
    /// does not stay pinned while Recap waits in the tray.
    fn grab<R>(
        &self,
        rect: PxRect,
        keep: bool,
        f: impl FnOnce(&mut [u8]) -> R,
    ) -> Result<R, CaptureError> {
        let (x, y) = (rect.x as i16, rect.y as i16);
        let (w, h) = (rect.width as u16, rect.height as u16);
        let size = rect.width as usize * rect.height as usize * 4;
        if self.shm_ok.load(Ordering::Relaxed) {
            let mut slot = self.shm.locked();
            if slot.as_ref().is_some_and(|s| s.size < size) {
                slot.take().expect("checked").release(&self.conn);
            }
            if slot.is_none() {
                match Shm::new(&self.conn, size) {
                    Ok(s) => *slot = Some(s),
                    Err(e) => {
                        if std::env::var_os("RECAP_DEBUG").is_some() {
                            eprintln!("recap: no MIT-SHM ({e}), using plain GetImage");
                        }
                        self.shm_ok.store(false, Ordering::Relaxed);
                    }
                }
            }
            if let Some(s) = slot.as_ref() {
                self.conn
                    .shm_get_image(
                        self.root,
                        x,
                        y,
                        w,
                        h,
                        !0,
                        ImageFormat::Z_PIXMAP.into(),
                        s.seg,
                        0,
                    )
                    .map_err(x11_err)?
                    .reply()
                    .map_err(x11_err)?;
                // SAFETY: the segment holds at least `size` bytes (checked above), the server
                // has finished writing (the reply came), and the mutex is held.
                let data = unsafe { std::slice::from_raw_parts_mut(s.addr, size) };
                let out = f(data);
                if !keep {
                    slot.take().expect("in use").release(&self.conn);
                }
                return Ok(out);
            }
        }
        let mut reply = self
            .conn
            .get_image(ImageFormat::Z_PIXMAP, self.root, x, y, w, h, !0)
            .map_err(x11_err)?
            .reply()
            .map_err(x11_err)?;
        if reply.data.len() < size {
            return Err(CaptureError::X11("short image".into()));
        }
        Ok(f(&mut reply.data[..size]))
    }

    /// RandR monitors (name, rect in root pixels).
    fn monitors(&self) -> Vec<(String, PxRect)> {
        if !self.randr {
            return Vec::new();
        }
        let Some(reply) = self
            .conn
            .randr_get_monitors(self.root, true)
            .ok()
            .and_then(|c| c.reply().ok())
        else {
            return Vec::new();
        };
        let names: Vec<_> = reply
            .monitors
            .iter()
            .map(|m| self.conn.get_atom_name(m.name).ok())
            .collect();
        reply
            .monitors
            .iter()
            .zip(names)
            .map(|(m, cookie)| {
                let name = cookie
                    .and_then(|c| c.reply().ok())
                    .map(|r| String::from_utf8_lossy(&r.name).into_owned())
                    .unwrap_or_default();
                (
                    name,
                    PxRect::new(m.x.into(), m.y.into(), m.width.into(), m.height.into()),
                )
            })
            .collect()
    }

    /// Where each screen Qt knows lies in root pixels: the RandR monitor of the same name
    /// (Qt names its screens after them), else Qt's own placement (native origin, size
    /// scaled).
    fn screen_rects(&self, screens: &[ScreenLayout]) -> Vec<PxRect> {
        let monitors = self.monitors();
        screens
            .iter()
            .map(|s| {
                monitors
                    .iter()
                    .find(|(name, _)| *name == s.name)
                    .or_else(|| (screens.len() == 1 && monitors.len() == 1).then(|| &monitors[0]))
                    .map(|(_, r)| *r)
                    .unwrap_or_else(|| {
                        PxRect::new(
                            s.logical.x,
                            s.logical.y,
                            s.scale.to_device(s.logical.width as f64).max(0) as u32,
                            s.scale.to_device(s.logical.height as f64).max(0) as u32,
                        )
                    })
            })
            .collect()
    }

    fn cardinals(&self, window: Window, property: Atom, kind: impl Into<Atom>) -> Vec<u32> {
        self.conn
            .get_property(false, window, property, kind, 0, 4096)
            .ok()
            .and_then(|c| c.reply().ok())
            .and_then(|r| r.value32().map(Iterator::collect))
            .unwrap_or_default()
    }

    /// The windows a click can snap to, topmost first, in root pixels.
    fn windows(&self) -> Result<Vec<WindowInfo>, CaptureError> {
        let a = &self.atoms;
        let mut stacking = self.cardinals(self.root, a._NET_CLIENT_LIST_STACKING, AtomEnum::WINDOW);
        if stacking.is_empty() {
            // Bottom-to-top order unknown, but better than nothing.
            stacking = self.cardinals(self.root, a._NET_CLIENT_LIST, AtomEnum::WINDOW);
        }
        let current = self
            .cardinals(self.root, a._NET_CURRENT_DESKTOP, AtomEnum::CARDINAL)
            .first()
            .copied();

        // Send every request first, then read the replies: one round trip in all.
        let c = &self.conn;
        let prop = |w, p, t: Atom, len| c.get_property(false, w, p, t, 0, len).ok();
        let pending: Vec<_> = stacking
            .iter()
            .map(|&w| {
                (
                    c.get_window_attributes(w).ok(),
                    c.get_geometry(w).ok(),
                    c.translate_coordinates(w, self.root, 0, 0).ok(),
                    prop(w, a._NET_WM_DESKTOP, AtomEnum::CARDINAL.into(), 1),
                    prop(w, a._NET_WM_STATE, AtomEnum::ATOM.into(), 64),
                    prop(w, a._NET_WM_WINDOW_TYPE, AtomEnum::ATOM.into(), 64),
                    prop(w, a._NET_FRAME_EXTENTS, AtomEnum::CARDINAL.into(), 4),
                    prop(w, a._NET_WM_NAME, a.UTF8_STRING, 256),
                    prop(w, AtomEnum::WM_NAME.into(), AtomEnum::ANY.into(), 256),
                )
            })
            .collect();
        let mut clients = Vec::with_capacity(pending.len());
        for (attrs, geom, pos, desktop, state, kind, extents, net_name, name) in pending {
            // A window that went away meanwhile has no replies: skip it.
            let (Some(attrs), Some(geom), Some(pos)) = (
                attrs.and_then(|c| c.reply().ok()),
                geom.and_then(|c| c.reply().ok()),
                pos.and_then(|c| c.reply().ok()),
            ) else {
                continue;
            };
            let read = |c: Option<
                x11rb::cookie::Cookie<'_, RustConnection, xproto::GetPropertyReply>,
            >| { c.and_then(|c| c.reply().ok()) };
            let u32s = |r: Option<xproto::GetPropertyReply>| -> Vec<u32> {
                r.and_then(|r| r.value32().map(Iterator::collect))
                    .unwrap_or_default()
            };
            let text = |r: Option<xproto::GetPropertyReply>| {
                r.filter(|r| r.format == 8 && !r.value.is_empty())
                    .map(|r| String::from_utf8_lossy(&r.value).into_owned())
            };
            let state = u32s(read(state));
            let kinds = u32s(read(kind));
            let ext = u32s(read(extents));
            clients.push(Client {
                title: text(read(net_name))
                    .or_else(|| text(read(name)))
                    .unwrap_or_default(),
                rect: PxRect::new(
                    pos.dst_x.into(),
                    pos.dst_y.into(),
                    geom.width.into(),
                    geom.height.into(),
                ),
                extents: [0, 1, 2, 3].map(|i| ext.get(i).copied().unwrap_or(0)),
                desktop: u32s(read(desktop)).first().copied(),
                viewable: attrs.map_state == MapState::VIEWABLE,
                hidden: state.contains(&a._NET_WM_STATE_HIDDEN),
                special: kinds.contains(&a._NET_WM_WINDOW_TYPE_DOCK)
                    || kinds.contains(&a._NET_WM_WINDOW_TYPE_DESKTOP),
            });
        }
        Ok(snappable(clients, current))
    }
}

/// A client window as EWMH describes it.
#[derive(Debug, Clone, Default)]
struct Client {
    title: String,
    /// The client area, in root pixels.
    rect: PxRect,
    /// `_NET_FRAME_EXTENTS`: left, right, top, bottom.
    extents: [u32; 4],
    /// `_NET_WM_DESKTOP`.
    desktop: Option<u32>,
    viewable: bool,
    /// `_NET_WM_STATE_HIDDEN` (minimised).
    hidden: bool,
    /// A dock (panel) or the desktop window.
    special: bool,
}

/// "On every desktop" (`_NET_WM_DESKTOP`).
const ALL_DESKTOPS: u32 = 0xFFFF_FFFF;

/// Windows a click can snap to, topmost first, from the client list bottom to top.
fn snappable(stacking: Vec<Client>, current: Option<u32>) -> Vec<WindowInfo> {
    stacking
        .into_iter()
        .rev()
        .filter(|c| c.viewable && !c.hidden && !c.special)
        .filter(|c| match (c.desktop, current) {
            (Some(d), Some(cur)) => d == cur || d == ALL_DESKTOPS,
            _ => true,
        })
        .filter(|c| c.rect.width > 0 && c.rect.height > 0)
        .map(|c| {
            let [l, r, t, b] = c.extents;
            WindowInfo {
                title: c.title,
                rect: PxRect::new(
                    c.rect.x - l as i32,
                    c.rect.y - t as i32,
                    c.rect.width + l + r,
                    c.rect.height + t + b,
                ),
            }
        })
        .collect()
}

/// The pointer image, premultiplied ARGB, top-left at (`x`, `y`) in root pixels.
struct Cursor {
    x: i32,
    y: i32,
    width: u32,
    height: u32,
    argb: Vec<u32>,
}

impl From<x11rb::protocol::xfixes::GetCursorImageReply> for Cursor {
    fn from(c: x11rb::protocol::xfixes::GetCursorImageReply) -> Self {
        Self {
            x: i32::from(c.x) - i32::from(c.xhot),
            y: i32::from(c.y) - i32::from(c.yhot),
            width: c.width.into(),
            height: c.height.into(),
            argb: c.cursor_image,
        }
    }
}

/// Draw `cursor` over BGRx pixels that show `at` (root pixels).
fn draw_cursor(data: &mut [u8], at: PxRect, cursor: &Cursor) {
    let c = PxRect::new(cursor.x, cursor.y, cursor.width, cursor.height);
    let Some(r) = c.intersect(&at) else {
        return;
    };
    for y in r.y..r.bottom() {
        for x in r.x..r.right() {
            let s = cursor.argb[((y - c.y) as u32 * c.width + (x - c.x) as u32) as usize];
            let alpha = s >> 24;
            if alpha == 0 {
                continue;
            }
            let i = ((y - at.y) as usize * at.width as usize + (x - at.x) as usize) * 4;
            let inv = 255 - alpha;
            for (k, shift) in [(0, 0), (1, 8), (2, 16)] {
                let src = (s >> shift) & 0xff;
                let dst = u32::from(data[i + k]);
                data[i + k] = (src + (dst * inv + 127) / 255).min(255) as u8;
            }
        }
    }
}

pub struct X11Backend {
    display: Arc<Display>,
}

impl X11Backend {
    /// `None` when there is no X display to talk to.
    pub fn connect() -> Option<Self> {
        match Display::connect() {
            Ok(display) => Some(Self {
                display: Arc::new(display),
            }),
            Err(e) => {
                eprintln!("recap: cannot use the X11 display: {e}");
                None
            }
        }
    }
}

impl CaptureBackend for X11Backend {
    fn name(&self) -> &'static str {
        "x11"
    }

    fn freeze(&self, screens: &[ScreenLayout]) -> Result<Frozen, CaptureError> {
        if screens.is_empty() {
            return Err(CaptureError::NoScreens);
        }
        let d = &self.display;
        // The windows first: listing them takes a round trip, grabbing several frames' time.
        let windows = d.windows().unwrap_or_else(|e| {
            eprintln!("recap: no window snapping this time (x11: {e})");
            Vec::new()
        });
        let root = d.root_rect()?;
        let rects = d.screen_rects(screens);
        // Each screen straight from the grabbed bytes: no root-sized copy in between.
        let screens = d.grab(root, false, |data| {
            screens
                .iter()
                .zip(rects)
                .map(|(s, rect)| {
                    crate::frozen_screen(s, rect, crate::bgrx_crop(data, root.width, rect))
                })
                .collect()
        })?;
        Ok(Frozen {
            desktop: FrozenDesktop { screens },
            windows,
        })
    }

    fn lists_windows(&self) -> bool {
        true
    }

    fn screencast(
        &self,
        screens: &[ScreenLayout],
        options: CastOptions,
    ) -> Result<Box<dyn Screencast>, CaptureError> {
        let rects = self.display.screen_rects(screens);
        let root = self.display.root_rect()?;
        let sink = CropSink::new(rects.len());
        for (i, r) in rects.iter().enumerate() {
            sink.set_size(i, r.size());
        }
        let scroller = (options.scroll_input && self.display.xtest).then(|| {
            Arc::new(X11Scroll {
                display: self.display.clone(),
                screens: rects.clone(),
            })
        });
        Ok(Box::new(X11Cast {
            display: self.display.clone(),
            sink,
            screens: rects,
            root,
            cursor: !options.hide_cursor,
            scroller,
            failed: AtomicBool::new(false),
        }))
    }
}

/// Recording on X11. There is no stream to follow: each frame is grabbed when the recorder
/// asks for it, so exactly as many are read as are written.
struct X11Cast {
    display: Arc<Display>,
    sink: Arc<CropSink>,
    /// Each screen in root pixels.
    screens: Vec<PxRect>,
    /// The root window when the cast started (the screens do not change during one).
    root: PxRect,
    /// Draw the pointer in (recording), or leave it out (scrolling capture).
    cursor: bool,
    scroller: Option<Arc<X11Scroll>>,
    /// A grab failed (logged once); later frames repeat the last good one.
    failed: AtomicBool,
}

impl X11Cast {
    fn capture(&self, crop: Crop) -> Result<(), CaptureError> {
        let Some(screen) = self.screens.get(crop.screen) else {
            return Ok(());
        };
        let d = &self.display;
        let global = crop.rect.translated(screen.x, screen.y);
        let Some(r) = global
            .intersect(screen)
            .and_then(|r| r.intersect(&self.root))
        else {
            return Ok(());
        };
        // Asked for before the image, read after it: one round trip for both.
        let cursor = (d.xfixes && self.cursor)
            .then(|| d.conn.xfixes_get_cursor_image().ok())
            .flatten();
        d.grab(r, true, |data| {
            if let Some(c) = cursor.and_then(|c| c.reply().ok()) {
                draw_cursor(data, r, &c.into());
            }
            let local = r.translated(-screen.x, -screen.y);
            self.sink.offer_at(
                crop.screen,
                local,
                r.width as usize * 4,
                PixelFormat::Bgrx,
                data,
            );
        })
    }
}

impl Screencast for X11Cast {
    fn sizes(&self) -> Vec<Option<PxSize>> {
        self.sink.sizes()
    }

    fn set_crop(&self, crop: Option<Crop>) {
        self.sink.set_crop(crop);
    }

    fn latest(&self) -> Option<Arc<VideoFrame>> {
        if let Some(crop) = self.sink.crop()
            && let Err(e) = self.capture(crop)
            && !self.failed.swap(true, Ordering::Relaxed)
        {
            eprintln!("recap: could not read the screen: {e}");
        }
        self.sink.latest()
    }

    fn auto_scroll(&self) -> Option<Arc<dyn AutoScroll>> {
        self.scroller.clone().map(|s| s as Arc<dyn AutoScroll>)
    }
}

/// The wheel on X11: XTest moves the pointer and presses buttons 4 (up) and 5 (down).
struct X11Scroll {
    display: Arc<Display>,
    /// Each screen in root pixels.
    screens: Vec<PxRect>,
}

impl AutoScroll for X11Scroll {
    fn scroll(&self, screen: usize, at: PxPoint, steps: i32) -> Result<(), CaptureError> {
        let Some(s) = self.screens.get(screen) else {
            return Ok(());
        };
        let d = &self.display;
        let (x, y) = ((s.x + at.x) as i16, (s.y + at.y) as i16);
        d.conn
            .xtest_fake_input(xproto::MOTION_NOTIFY_EVENT, 0, 0, d.root, x, y, 0)
            .map_err(x11_err)?;
        let button = if steps > 0 { 5 } else { 4 };
        for _ in 0..steps.unsigned_abs() {
            for kind in [xproto::BUTTON_PRESS_EVENT, xproto::BUTTON_RELEASE_EVENT] {
                d.conn
                    .xtest_fake_input(kind, button, 0, d.root, 0, 0, 0)
                    .map_err(x11_err)?;
            }
        }
        d.conn.flush().map_err(x11_err)?;
        Ok(())
    }
}

/// A connection of Recap's own for small requests about its windows, made on first use.
fn own_connection() -> Option<&'static (RustConnection, usize)> {
    static CONN: OnceLock<Option<(RustConnection, usize)>> = OnceLock::new();
    CONN.get_or_init(|| RustConnection::connect(None).ok())
        .as_ref()
}

/// Whether a compositing manager runs (it owns `_NET_WM_CM_S<screen>`). Without one,
/// translucent windows are not blended with what is under them: the transparent parts of
/// the recording overlay would show black, on screen and in the video.
pub fn compositing() -> bool {
    static ATOM: OnceLock<Option<Atom>> = OnceLock::new();
    let Some((conn, screen)) = own_connection() else {
        return false;
    };
    let atom = ATOM.get_or_init(|| {
        let name = format!("_NET_WM_CM_S{screen}");
        let reply = conn
            .intern_atom(false, name.as_bytes())
            .ok()?
            .reply()
            .ok()?;
        Some(reply.atom)
    });
    atom.and_then(|a| conn.get_selection_owner(a).ok())
        .and_then(|c| c.reply().ok())
        .is_some_and(|o| o.owner != x11rb::NONE)
}

/// Which shape of a window to set.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Shape {
    /// Where pointer input lands; what is drawn is unchanged.
    Input,
    /// What is drawn at all (and so also where input can land).
    Bounding,
}

/// Limit `window` (one of Recap's) to `region`, in device pixels relative to it:
/// `Some(&[])` is nothing at all, `None` the whole window again. Does nothing without an X
/// display or the SHAPE extension.
pub fn set_shape(window: u32, kind: Shape, region: Option<&[PxRect]>) {
    let Some((conn, _)) = own_connection() else {
        return;
    };
    if window == 0
        || conn
            .extension_information(shape::X11_EXTENSION_NAME)
            .ok()
            .flatten()
            .is_none()
    {
        return;
    }
    let kind = match kind {
        Shape::Input => shape::SK::INPUT,
        Shape::Bounding => shape::SK::BOUNDING,
    };
    let sent = match region {
        Some(rects) => {
            let rects: Vec<xproto::Rectangle> = rects
                .iter()
                .map(|r| xproto::Rectangle {
                    x: r.x as i16,
                    y: r.y as i16,
                    width: r.width.min(u16::MAX.into()) as u16,
                    height: r.height.min(u16::MAX.into()) as u16,
                })
                .collect();
            conn.shape_rectangles(
                shape::SO::SET,
                kind,
                xproto::ClipOrdering::UNSORTED,
                window,
                0,
                0,
                &rects,
            )
            .map(drop)
        }
        None => conn
            .shape_mask(shape::SO::SET, kind, window, 0, 0, x11rb::NONE)
            .map(drop),
    };
    if let Err(e) = sent.and_then(|()| conn.flush()) {
        eprintln!("recap: could not set a window shape: {e}");
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use recap_core::Scale;

    fn client(title: &str, x: i32, y: i32, w: u32, h: u32) -> Client {
        Client {
            title: title.into(),
            rect: PxRect::new(x, y, w, h),
            viewable: true,
            ..Client::default()
        }
    }

    #[test]
    fn snappable_windows_are_topmost_first_with_their_frames() {
        let mut framed = client("framed", 100, 130, 400, 300);
        framed.extents = [2, 2, 30, 2];
        let out = snappable(
            vec![
                client("bottom", 0, 0, 50, 50),
                framed,
                client("top", 10, 10, 20, 20),
            ],
            Some(0),
        );
        let titles: Vec<&str> = out.iter().map(|w| w.title.as_str()).collect();
        assert_eq!(titles, ["top", "framed", "bottom"]);
        assert_eq!(out[1].rect, PxRect::new(98, 100, 404, 332));
    }

    #[test]
    fn hidden_docks_and_other_desktops_are_skipped() {
        let mut other = client("other desktop", 0, 0, 10, 10);
        other.desktop = Some(1);
        let mut sticky = client("sticky", 0, 0, 10, 10);
        sticky.desktop = Some(ALL_DESKTOPS);
        let mut here = client("here", 0, 0, 10, 10);
        here.desktop = Some(0);
        let mut minimised = client("minimised", 0, 0, 10, 10);
        minimised.hidden = true;
        let mut panel = client("panel", 0, 0, 10, 10);
        panel.special = true;
        let mut unmapped = client("unmapped", 0, 0, 10, 10);
        unmapped.viewable = false;
        let empty = client("empty", 0, 0, 0, 10);
        let out = snappable(
            vec![other, sticky, here, minimised, panel, unmapped, empty],
            Some(0),
        );
        let titles: Vec<&str> = out.iter().map(|w| w.title.as_str()).collect();
        assert_eq!(titles, ["here", "sticky"]);
    }

    #[test]
    fn without_desktops_everything_mapped_counts() {
        let mut w = client("w", 0, 0, 10, 10);
        w.desktop = Some(3);
        assert_eq!(snappable(vec![w], None).len(), 1);
    }

    #[test]
    fn the_cursor_is_blended_where_it_overlaps() {
        // 3×2 grey region at (10, 20); a 2×2 cursor at (11, 21): only its top-left pixel
        // lands inside, half-transparent white (premultiplied).
        let at = PxRect::new(10, 20, 3, 2);
        let mut data = vec![100u8; 3 * 2 * 4];
        let cursor = Cursor {
            x: 11,
            y: 21,
            width: 2,
            height: 2,
            argb: vec![0x80_80_80_80, 0xff_00_00_ff, 0, 0],
        };
        draw_cursor(&mut data, at, &cursor);
        let px = |x: usize, y: usize| &data[(y * 3 + x) * 4..(y * 3 + x) * 4 + 3];
        assert_eq!(px(0, 0), [100, 100, 100]);
        assert_eq!(px(1, 1), [128 + 50, 128 + 50, 128 + 50]);
        // Opaque blue (ARGB 0xff0000ff): B first in memory.
        assert_eq!(px(2, 1), [255, 0, 0]);
    }

    /// Against a real X server, without a window manager (CI runs it under Xvfb):
    /// `xvfb-run -s '-screen 0 640x480x24' cargo test -p recap-capture x11_live -- --ignored`
    ///
    /// A red window with a known place and title: the freeze must show it, list it as the
    /// client list says, and record it.
    #[test]
    #[ignore = "needs an X server ($DISPLAY)"]
    fn x11_live() {
        use x11rb::protocol::xproto::{CreateWindowAux, PropMode, WindowClass};
        use x11rb::wrapper::ConnectionExt as _;

        let (conn, screen) = RustConnection::connect(None).expect("an X server");
        let root = conn.setup().roots[screen].root;
        let (rw, rh) = (
            conn.setup().roots[screen].width_in_pixels,
            conn.setup().roots[screen].height_in_pixels,
        );
        let atoms = Atoms::new(&conn).unwrap().reply().unwrap();
        let win = conn.generate_id().unwrap();
        conn.create_window(
            x11rb::COPY_DEPTH_FROM_PARENT,
            win,
            root,
            20,
            30,
            64,
            48,
            0,
            WindowClass::INPUT_OUTPUT,
            x11rb::COPY_FROM_PARENT,
            // Override-redirect: placed exactly here even if a window manager runs.
            &CreateWindowAux::new()
                .background_pixel(0x00ff_0000)
                .override_redirect(1),
        )
        .unwrap();
        conn.change_property8(
            PropMode::REPLACE,
            win,
            atoms._NET_WM_NAME,
            atoms.UTF8_STRING,
            "Probé".as_bytes(),
        )
        .unwrap();
        conn.change_property32(
            PropMode::REPLACE,
            root,
            atoms._NET_CLIENT_LIST_STACKING,
            AtomEnum::WINDOW,
            &[win],
        )
        .unwrap();
        conn.map_window(win).unwrap();
        conn.sync().unwrap();
        std::thread::sleep(std::time::Duration::from_millis(100));

        let backend = X11Backend::connect().expect("connects");
        assert_eq!(backend.name(), "x11");
        let screens = [ScreenLayout {
            name: "any".into(),
            logical: PxRect::new(0, 0, rw.into(), rh.into()),
            scale: Scale(1.0),
        }];
        let frozen = backend.freeze(&screens).unwrap();
        let s = &frozen.desktop.screens[0];
        assert_eq!(s.frame.size(), PxSize::new(rw.into(), rh.into()));
        assert_eq!(
            s.frame.pixel(recap_core::PxPoint::new(40, 50)),
            Some([255, 0, 0, 255])
        );
        assert_eq!(
            frozen.windows,
            [WindowInfo {
                title: "Probé".into(),
                rect: PxRect::new(20, 30, 64, 48)
            }]
        );

        let cast = backend.screencast(&screens, CastOptions::RECORD).unwrap();
        assert_eq!(cast.sizes(), [Some(PxSize::new(rw.into(), rh.into()))]);
        cast.set_crop(Some(Crop {
            screen: 0,
            rect: PxRect::new(10, 20, 40, 30),
        }));
        let f = cast.latest().expect("a frame on demand");
        assert_eq!((f.size, f.format), (PxSize::new(40, 30), PixelFormat::Bgrx));
        // (30, 40) on screen is red: (20, 20) in the crop. The pointer may be drawn over
        // other pixels, but Xvfb starts it in the middle of the screen.
        let i = (20 * 40 + 20) * 4;
        assert_eq!(f.data[i..i + 3], [0, 0, 255]);

        // Our own windows' input shape: only accepted, nothing to see.
        set_shape(win, Shape::Input, Some(&[PxRect::new(0, 0, 10, 10)]));
        set_shape(win, Shape::Bounding, None);
        assert!(!compositing(), "nothing composites under Xvfb");

        conn.delete_property(root, atoms._NET_CLIENT_LIST_STACKING)
            .unwrap();
        conn.destroy_window(win).unwrap();
        conn.sync().unwrap();
    }
}
