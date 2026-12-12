//! Reading the screen with GDI: what the user sees, composed by DWM, in device pixels.

use recap_core::PxRect;
use windows_sys::Win32::Graphics::Gdi::{
    BI_RGB, BITMAPINFO, BITMAPINFOHEADER, BitBlt, CreateCompatibleDC, CreateDIBSection,
    DIB_RGB_COLORS, DeleteDC, DeleteObject, GdiFlush, GetDC, HBITMAP, HDC, ReleaseDC, SRCCOPY,
    SelectObject,
};

use crate::CaptureError;

/// GDI handles, released in reverse order however the grab ends.
struct Dcs {
    screen: HDC,
    memory: HDC,
    bitmap: HBITMAP,
}

impl Drop for Dcs {
    fn drop(&mut self) {
        // SAFETY: each handle is ours and released once; null ones were never made.
        unsafe {
            if !self.bitmap.is_null() {
                DeleteObject(self.bitmap);
            }
            if !self.memory.is_null() {
                DeleteDC(self.memory);
            }
            ReleaseDC(std::ptr::null_mut(), self.screen);
        }
    }
}

fn failed(what: &str) -> CaptureError {
    CaptureError::Io(std::io::Error::other(format!(
        "{what}: {}",
        std::io::Error::last_os_error()
    )))
}

/// `rect` of the desktop (device pixels) as BGRx rows, top to bottom.
///
/// No `CAPTUREBLT`: with DWM the screen already includes layered windows, and the flag
/// makes the pointer flicker.
pub fn grab(rect: PxRect) -> Result<Vec<u8>, CaptureError> {
    let (w, h) = (rect.width as i32, rect.height as i32);
    if w <= 0 || h <= 0 {
        return Err(CaptureError::NoScreens);
    }
    // SAFETY: plain GDI calls on handles we own (see Dcs); `bits` points at the DIB's
    // w × h × 4 bytes for as long as `bitmap` lives, and is only read after GdiFlush.
    unsafe {
        let screen = GetDC(std::ptr::null_mut());
        if screen.is_null() {
            return Err(failed("GetDC"));
        }
        let mut dcs = Dcs {
            screen,
            memory: CreateCompatibleDC(screen),
            bitmap: std::ptr::null_mut(),
        };
        if dcs.memory.is_null() {
            return Err(failed("CreateCompatibleDC"));
        }
        let info = BITMAPINFO {
            bmiHeader: BITMAPINFOHEADER {
                biSize: size_of::<BITMAPINFOHEADER>() as u32,
                biWidth: w,
                // Negative: rows top to bottom.
                biHeight: -h,
                biPlanes: 1,
                biBitCount: 32,
                biCompression: BI_RGB,
                ..Default::default()
            },
            ..Default::default()
        };
        let mut bits = std::ptr::null_mut();
        dcs.bitmap = CreateDIBSection(
            screen,
            &info,
            DIB_RGB_COLORS,
            &mut bits,
            std::ptr::null_mut(),
            0,
        );
        if dcs.bitmap.is_null() || bits.is_null() {
            return Err(failed("CreateDIBSection"));
        }
        let old = SelectObject(dcs.memory, dcs.bitmap);
        let ok = BitBlt(dcs.memory, 0, 0, w, h, screen, rect.x, rect.y, SRCCOPY);
        SelectObject(dcs.memory, old);
        if ok == 0 {
            return Err(failed("BitBlt"));
        }
        GdiFlush();
        let len = w as usize * h as usize * 4;
        Ok(std::slice::from_raw_parts(bits as *const u8, len).to_vec())
    }
}
