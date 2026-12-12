//! Reading the screen with GDI: what the user sees, composed by DWM, in device pixels. The
//! freeze reads the whole desktop once; recording keeps a [`Canvas`] the size of the region
//! and draws the pointer into it.

use std::collections::HashMap;

use recap_core::PxRect;
use windows_sys::Win32::Graphics::Gdi::{
    BI_RGB, BITMAPINFO, BITMAPINFOHEADER, BitBlt, CreateCompatibleDC, CreateDIBSection,
    DIB_RGB_COLORS, DeleteDC, DeleteObject, GdiFlush, GetDC, HBITMAP, HDC, HGDIOBJ, ReleaseDC,
    SRCCOPY, SelectObject,
};
use windows_sys::Win32::UI::WindowsAndMessaging::{
    CURSOR_SHOWING, CURSORINFO, DI_NORMAL, DrawIconEx, GetCursorInfo, GetIconInfo, HCURSOR,
    ICONINFO,
};

use crate::CaptureError;

fn failed(what: &str) -> CaptureError {
    CaptureError::Io(std::io::Error::other(format!(
        "{what}: {}",
        std::io::Error::last_os_error()
    )))
}

/// A BGRx bitmap that GDI can draw into, rows top to bottom.
pub struct Canvas {
    memory: HDC,
    bitmap: HBITMAP,
    /// What `memory` held before `bitmap`, put back on drop.
    old: HGDIOBJ,
    bits: *mut u8,
    width: u32,
    height: u32,
}

// SAFETY: the handles belong to this canvas alone and GDI objects are not tied to a thread;
// it is used from one thread at a time (`&mut self`, or behind a mutex).
unsafe impl Send for Canvas {}

impl Drop for Canvas {
    fn drop(&mut self) {
        // SAFETY: our own handles, released once, the bitmap after it is deselected.
        unsafe {
            SelectObject(self.memory, self.old);
            DeleteObject(self.bitmap);
            DeleteDC(self.memory);
        }
    }
}

impl Canvas {
    pub fn new(width: u32, height: u32) -> Result<Self, CaptureError> {
        if width == 0 || height == 0 {
            return Err(CaptureError::NoScreens);
        }
        // SAFETY: plain GDI calls; every handle made is either stored in the canvas (and
        // released by Drop) or released here when a later step fails.
        unsafe {
            let screen = GetDC(std::ptr::null_mut());
            if screen.is_null() {
                return Err(failed("GetDC"));
            }
            let memory = CreateCompatibleDC(screen);
            let info = BITMAPINFO {
                bmiHeader: BITMAPINFOHEADER {
                    biSize: size_of::<BITMAPINFOHEADER>() as u32,
                    biWidth: width as i32,
                    // Negative: rows top to bottom.
                    biHeight: -(height as i32),
                    biPlanes: 1,
                    biBitCount: 32,
                    biCompression: BI_RGB,
                    ..Default::default()
                },
                ..Default::default()
            };
            let mut bits = std::ptr::null_mut();
            let bitmap = CreateDIBSection(
                screen,
                &info,
                DIB_RGB_COLORS,
                &mut bits,
                std::ptr::null_mut(),
                0,
            );
            ReleaseDC(std::ptr::null_mut(), screen);
            if memory.is_null() || bitmap.is_null() || bits.is_null() {
                let e = failed("CreateDIBSection");
                if !bitmap.is_null() {
                    DeleteObject(bitmap);
                }
                if !memory.is_null() {
                    DeleteDC(memory);
                }
                return Err(e);
            }
            let old = SelectObject(memory, bitmap);
            Ok(Self {
                memory,
                bitmap,
                old,
                bits: bits.cast(),
                width,
                height,
            })
        }
    }

    pub fn width(&self) -> u32 {
        self.width
    }

    pub fn height(&self) -> u32 {
        self.height
    }

    /// Copy the screen at `from` (device pixels, the canvas's size) into the canvas.
    ///
    /// No `CAPTUREBLT`: with DWM the screen already includes layered windows, and the flag
    /// makes the pointer flicker.
    pub fn blit(&mut self, from: PxRect) -> Result<(), CaptureError> {
        // SAFETY: the screen DC is released right after; `memory` holds our bitmap.
        unsafe {
            let screen = GetDC(std::ptr::null_mut());
            if screen.is_null() {
                return Err(failed("GetDC"));
            }
            let ok = BitBlt(
                self.memory,
                0,
                0,
                self.width as i32,
                self.height as i32,
                screen,
                from.x,
                from.y,
                SRCCOPY,
            );
            ReleaseDC(std::ptr::null_mut(), screen);
            if ok == 0 {
                return Err(failed("BitBlt"));
            }
        }
        Ok(())
    }

    /// The pixels, once GDI has finished drawing.
    pub fn pixels(&self) -> &[u8] {
        // SAFETY: `bits` points at the DIB's width × height × 4 bytes while the bitmap lives;
        // GdiFlush makes queued drawing land first.
        unsafe {
            GdiFlush();
            std::slice::from_raw_parts(self.bits, self.len())
        }
    }

    pub fn pixels_mut(&mut self) -> &mut [u8] {
        // SAFETY: as in `pixels`, and `&mut self` keeps GDI from drawing meanwhile.
        unsafe {
            GdiFlush();
            std::slice::from_raw_parts_mut(self.bits, self.len())
        }
    }

    fn len(&self) -> usize {
        self.width as usize * self.height as usize * 4
    }

    /// Draw `pointer` where it is over `at` (the device-pixel rect the canvas shows).
    /// Windows draws it, so every kind of cursor (colour, monochrome, inverting) looks as on
    /// screen.
    pub fn draw_cursor(&mut self, at: PxRect, pointer: Pointer, cursors: &mut Cursors) {
        let (cursor, x, y) = pointer;
        let cursor = cursor as HCURSOR;
        let (hx, hy) = cursors.hotspot(cursor);
        // SAFETY: the cursor handle is the system's, only drawn.
        unsafe {
            DrawIconEx(
                self.memory,
                x - hx - at.x,
                y - hy - at.y,
                cursor,
                0,
                0,
                0,
                std::ptr::null_mut(),
                DI_NORMAL,
            );
        }
    }
}

/// The pointer as shown: its cursor (an `HCURSOR`, as a number so state holding it can be
/// sent) and where it is, in device pixels of the desktop.
pub type Pointer = (usize, i32, i32);

/// The pointer, if it is shown.
pub fn pointer() -> Option<Pointer> {
    let mut info = CURSORINFO {
        cbSize: size_of::<CURSORINFO>() as u32,
        ..Default::default()
    };
    // SAFETY: `info` has its size set.
    let ok = unsafe { GetCursorInfo(&mut info) } != 0;
    (ok && info.flags & CURSOR_SHOWING != 0 && !info.hCursor.is_null()).then_some((
        info.hCursor as usize,
        info.ptScreenPos.x,
        info.ptScreenPos.y,
    ))
}

/// Each cursor's hot spot, looked up once.
#[derive(Default)]
pub struct Cursors {
    hotspots: HashMap<usize, (i32, i32)>,
}

impl Cursors {
    fn hotspot(&mut self, cursor: HCURSOR) -> (i32, i32) {
        *self.hotspots.entry(cursor as usize).or_insert_with(|| {
            let mut info = ICONINFO::default();
            // SAFETY: GetIconInfo makes copies of the cursor's bitmaps, deleted here.
            unsafe {
                if GetIconInfo(cursor, &mut info) == 0 {
                    return (0, 0);
                }
                if !info.hbmMask.is_null() {
                    DeleteObject(info.hbmMask);
                }
                if !info.hbmColor.is_null() {
                    DeleteObject(info.hbmColor);
                }
            }
            (info.xHotspot as i32, info.yHotspot as i32)
        })
    }
}

/// `rect` of the desktop (device pixels) on a canvas: BGRx rows, top to bottom.
pub fn grab(rect: PxRect) -> Result<Canvas, CaptureError> {
    let mut canvas = Canvas::new(rect.width, rect.height)?;
    canvas.blit(rect)?;
    Ok(canvas)
}
