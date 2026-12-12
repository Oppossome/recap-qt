//! The tray icon on Windows (docs/03-windows §07): `Shell_NotifyIcon` with a hidden window
//! and a native popup menu, on a thread of its own. Not `QSystemTrayIcon`, which needs
//! QtWidgets (architecture §02).
//!
//! The async side writes what the icon should show into [`WANTED`] and pokes the window;
//! the window thread does every Shell call. Left and right click open the menu, middle click
//! opens History. Explorer forgets icons when it restarts, so `TaskbarCreated` adds it again.

use std::cell::Cell;
use std::sync::atomic::{AtomicIsize, Ordering};
use std::sync::{Mutex, OnceLock, mpsc};
use std::time::Duration;

use recap_core::settings::Shortcuts;
use recap_core::sync::MutexExt;
use windows_sys::Win32::Foundation::{HWND, LPARAM, LRESULT, POINT, WPARAM};
use windows_sys::Win32::Graphics::Gdi::{
    BI_RGB, BITMAPINFO, BITMAPINFOHEADER, CreateBitmap, CreateDIBSection, DIB_RGB_COLORS,
    DeleteObject,
};
use windows_sys::Win32::System::LibraryLoader::GetModuleHandleW;
use windows_sys::Win32::UI::Shell::{
    NIF_ICON, NIF_MESSAGE, NIF_SHOWTIP, NIF_TIP, NIM_ADD, NIM_DELETE, NIM_MODIFY, NIM_SETVERSION,
    NIN_SELECT, NINF_KEY, NOTIFYICON_VERSION_4, NOTIFYICONDATAW, Shell_NotifyIconW,
};
use windows_sys::Win32::UI::WindowsAndMessaging::{
    AppendMenuW, CreateIconIndirect, CreatePopupMenu, CreateWindowExW, DefWindowProcW, DestroyIcon,
    DestroyMenu, DestroyWindow, DispatchMessageW, GetCursorPos, GetMessageW, GetSystemMetrics,
    HICON, ICONINFO, MF_ENABLED, MF_GRAYED, MF_SEPARATOR, MF_STRING, MSG, PostMessageW,
    PostQuitMessage, RegisterClassW, RegisterWindowMessageW, SM_CXSMICON, SM_MENUDROPALIGNMENT,
    SendMessageW, SetForegroundWindow, TPM_LEFTALIGN, TPM_NONOTIFY, TPM_RETURNCMD, TPM_RIGHTALIGN,
    TPM_RIGHTBUTTON, TrackPopupMenuEx, WM_APP, WM_CLOSE, WM_CONTEXTMENU, WM_DESTROY, WM_MBUTTONUP,
    WM_NULL, WNDCLASSW,
};

use super::menu::{self, Entry, TrayState};
use super::state;
use crate::bridge::daemon::deliver;
use crate::command::Command;
use crate::context;

/// The icon's own messages: clicks on it, and "[`WANTED`] changed".
const WM_TRAY: u32 = WM_APP + 1;
const WM_SYNC: u32 = WM_APP + 2;
const ICON_ID: u32 = 1;
/// Enter or Space on the focused icon (`NIN_KEYSELECT`, which windows-sys leaves out).
const NIN_KEYSELECT: u32 = NIN_SELECT | NINF_KEY;
/// A command that freezes the screens waits for the menu's fade-out (architecture §02 ›
/// Freezing after a tray click). The menu call itself returns once the menu has closed.
const SETTLE: Duration = Duration::from_millis(300);

/// What the icon should show.
#[derive(Default)]
struct Wanted {
    show: bool,
    shortcuts: Shortcuts,
    state: TrayState,
}

static WANTED: OnceLock<Mutex<Wanted>> = OnceLock::new();
/// The hidden window, once it exists (0 before).
static WINDOW: AtomicIsize = AtomicIsize::new(0);

fn wanted() -> &'static Mutex<Wanted> {
    WANTED.get_or_init(Default::default)
}

fn window() -> HWND {
    WINDOW.load(Ordering::Acquire) as HWND
}

fn debug(message: impl std::fmt::Display) {
    if std::env::var_os("RECAP_DEBUG").is_some() {
        eprintln!("recap: tray: {message}");
    }
}

/// Show the tray icon while `general.tray_icon` is on, kept up to date with the shortcuts
/// and the recording.
pub fn follow() {
    if !start() {
        eprintln!("recap: could not show the tray icon");
        return;
    }
    let ctx = context::get();
    let mut settings = ctx.settings.subscribe();
    let mut st = state().subscribe();
    ctx.runtime.spawn(async move {
        loop {
            {
                let s = settings.borrow_and_update();
                let mut w = wanted().locked();
                w.show = s.general.tray_icon;
                w.shortcuts = s.shortcuts.clone();
                w.state = st.borrow_and_update().clone();
            }
            unsafe { PostMessageW(window(), WM_SYNC, 0, 0) };
            tokio::select! {
                r = settings.changed() => if r.is_err() { break },
                r = st.changed() => if r.is_err() { break },
            }
        }
    });
}

/// Take the icon away now: Windows leaves a dead one behind a process that just exits,
/// until the pointer passes over it.
pub fn hide() {
    let hwnd = window();
    if !hwnd.is_null() {
        unsafe { SendMessageW(hwnd, WM_CLOSE, 0, 0) };
    }
}

/// Start the window thread. Returns once the window exists.
fn start() -> bool {
    let (tx, rx) = mpsc::channel();
    let spawned = std::thread::Builder::new()
        .name("recap-tray".into())
        .spawn(move || unsafe {
            let instance = GetModuleHandleW(std::ptr::null());
            let class = wide("RecapTray");
            let wc = WNDCLASSW {
                lpfnWndProc: Some(window_proc),
                hInstance: instance,
                lpszClassName: class.as_ptr(),
                ..std::mem::zeroed()
            };
            RegisterClassW(&wc);
            // A plain top-level window that is never shown: a message-only window would
            // not hear the TaskbarCreated broadcast.
            let hwnd = CreateWindowExW(
                0,
                class.as_ptr(),
                class.as_ptr(),
                0,
                0,
                0,
                0,
                0,
                std::ptr::null_mut(),
                std::ptr::null_mut(),
                instance,
                std::ptr::null(),
            );
            WINDOW.store(hwnd as isize, Ordering::Release);
            let _ = tx.send(!hwnd.is_null());
            if hwnd.is_null() {
                return;
            }
            let mut msg: MSG = std::mem::zeroed();
            while GetMessageW(&mut msg, std::ptr::null_mut(), 0, 0) > 0 {
                DispatchMessageW(&msg);
            }
        });
    spawned.is_ok() && rx.recv().unwrap_or(false)
}

fn taskbar_created() -> u32 {
    static MESSAGE: OnceLock<u32> = OnceLock::new();
    *MESSAGE.get_or_init(|| unsafe { RegisterWindowMessageW(wide("TaskbarCreated").as_ptr()) })
}

thread_local! {
    /// Window thread only: the icon is in the notification area.
    static ADDED: Cell<bool> = const { Cell::new(false) };
    /// Window thread only: the two icons (idle, recording), made on first use.
    static ICONS: Cell<[HICON; 2]> = const { Cell::new([std::ptr::null_mut(); 2]) };
}

unsafe extern "system" fn window_proc(
    hwnd: HWND,
    msg: u32,
    wparam: WPARAM,
    lparam: LPARAM,
) -> LRESULT {
    match msg {
        WM_SYNC => sync(hwnd),
        WM_TRAY => match (lparam & 0xffff) as u32 {
            NIN_SELECT | NIN_KEYSELECT | WM_CONTEXTMENU => {
                // Version 4 passes the anchor in `wparam`; a mouse click has the pointer.
                let mut at = POINT {
                    x: (wparam & 0xffff) as i16 as i32,
                    y: ((wparam >> 16) & 0xffff) as i16 as i32,
                };
                if (lparam & 0xffff) as u32 != NIN_KEYSELECT {
                    unsafe { GetCursorPos(&mut at) };
                }
                show_menu(hwnd, at);
            }
            WM_MBUTTONUP if menu::history_available(&wanted().locked().state) => {
                deliver(Command::History);
            }
            _ => {}
        },
        WM_CLOSE => {
            remove(hwnd);
            unsafe { DestroyWindow(hwnd) };
        }
        WM_DESTROY => {
            WINDOW.store(0, Ordering::Release);
            for icon in ICONS.get() {
                if !icon.is_null() {
                    unsafe { DestroyIcon(icon) };
                }
            }
            unsafe { PostQuitMessage(0) };
        }
        m if m == taskbar_created() => {
            debug("taskbar restarted");
            ADDED.set(false);
            sync(hwnd);
        }
        _ => return unsafe { DefWindowProcW(hwnd, msg, wparam, lparam) },
    }
    0
}

/// Make the icon match [`WANTED`].
fn sync(hwnd: HWND) {
    let (show, recording, tip) = {
        let w = wanted().locked();
        let extra = menu::tooltip(&w.state);
        let tip = if extra.is_empty() {
            "Recap".to_owned()
        } else {
            format!("Recap · {extra}")
        };
        (w.show, w.state.recording.is_some(), tip)
    };
    if !show {
        remove(hwnd);
        return;
    }
    let mut data = icon_data(hwnd);
    data.uFlags = NIF_MESSAGE | NIF_ICON | NIF_TIP | NIF_SHOWTIP;
    data.uCallbackMessage = WM_TRAY;
    data.hIcon = icon(recording);
    copy_wide(&mut data.szTip, &tip);
    if ADDED.get() {
        unsafe { Shell_NotifyIconW(NIM_MODIFY, &data) };
        return;
    }
    // Fails while Explorer is not running (TaskbarCreated brings us back), and if the icon is
    // still there after all: then it is ours to update.
    if unsafe { Shell_NotifyIconW(NIM_ADD, &data) } == 0
        && unsafe { Shell_NotifyIconW(NIM_MODIFY, &data) } == 0
    {
        debug("no notification area yet");
        return;
    }
    data.Anonymous.uVersion = NOTIFYICON_VERSION_4;
    unsafe { Shell_NotifyIconW(NIM_SETVERSION, &data) };
    ADDED.set(true);
}

fn remove(hwnd: HWND) {
    if ADDED.replace(false) {
        unsafe { Shell_NotifyIconW(NIM_DELETE, &icon_data(hwnd)) };
    }
}

fn icon_data(hwnd: HWND) -> NOTIFYICONDATAW {
    NOTIFYICONDATAW {
        cbSize: std::mem::size_of::<NOTIFYICONDATAW>() as u32,
        hWnd: hwnd,
        uID: ICON_ID,
        ..unsafe { std::mem::zeroed() }
    }
}

/// The menu at `at`; runs the chosen item.
fn show_menu(hwnd: HWND, at: POINT) {
    let entries = {
        let w = wanted().locked();
        menu::menu(&w.shortcuts, &w.state)
    };
    let chosen = unsafe {
        let popup = CreatePopupMenu();
        for e in &entries {
            match e {
                Entry::Separator(_) => {
                    AppendMenuW(popup, MF_SEPARATOR, 0, std::ptr::null());
                }
                Entry::Item(i) => {
                    let flags = MF_STRING | if i.enabled { MF_ENABLED } else { MF_GRAYED };
                    let text = wide(&menu_text(i.label, i.shortcut.as_deref()));
                    AppendMenuW(popup, flags, i.id as usize, text.as_ptr());
                }
            }
        }
        // Without this the menu does not close when the user clicks elsewhere.
        SetForegroundWindow(hwnd);
        let align = if GetSystemMetrics(SM_MENUDROPALIGNMENT) != 0 {
            TPM_RIGHTALIGN
        } else {
            TPM_LEFTALIGN
        };
        let id = TrackPopupMenuEx(
            popup,
            TPM_RETURNCMD | TPM_NONOTIFY | TPM_RIGHTBUTTON | align,
            at.x,
            at.y,
            hwnd,
            std::ptr::null(),
        );
        PostMessageW(hwnd, WM_NULL, 0, 0);
        DestroyMenu(popup);
        id
    };
    // 0: closed without a choice.
    let Some(Entry::Item(item)) = entries
        .into_iter()
        .find(|e| chosen != 0 && e.id() == chosen)
    else {
        return;
    };
    if !item.enabled {
        return;
    }
    let cmd = item.command;
    if cmd.freezes_screens() {
        context::get().runtime.spawn(async move {
            tokio::time::sleep(SETTLE).await;
            deliver(cmd);
        });
    } else {
        deliver(cmd);
    }
}

/// `Record\tCtrl+Print`: Windows shows the part after the tab as the item's keys. `&`
/// would mark an access key, and Windows calls Super "Win".
fn menu_text(label: &str, shortcut: Option<&str>) -> String {
    let mut text = label.replace('&', "&&");
    if let Some(keys) = shortcut {
        text.push('\t');
        text.push_str(&keys.replace("Super", "Win").replace('&', "&&"));
    }
    text
}

/// The icon at the small-icon size, made once per state.
fn icon(recording: bool) -> HICON {
    let mut icons = ICONS.get();
    let slot = &mut icons[recording as usize];
    if slot.is_null() {
        let size = unsafe { GetSystemMetrics(SM_CXSMICON) }.clamp(16, 256);
        *slot = make_icon(size, recording);
        ICONS.set(icons);
    }
    icons[recording as usize]
}

fn make_icon(size: i32, recording: bool) -> HICON {
    let argb = super::icon::render(size as u32, recording);
    unsafe {
        let info = BITMAPINFO {
            bmiHeader: BITMAPINFOHEADER {
                biSize: std::mem::size_of::<BITMAPINFOHEADER>() as u32,
                biWidth: size,
                // Negative: top-down rows, like `render`.
                biHeight: -size,
                biPlanes: 1,
                biBitCount: 32,
                biCompression: BI_RGB,
                ..std::mem::zeroed()
            },
            ..std::mem::zeroed()
        };
        let mut bits: *mut std::ffi::c_void = std::ptr::null_mut();
        let color = CreateDIBSection(
            std::ptr::null_mut(),
            &info,
            DIB_RGB_COLORS,
            &mut bits,
            std::ptr::null_mut(),
            0,
        );
        if color.is_null() || bits.is_null() {
            return std::ptr::null_mut();
        }
        let out = std::slice::from_raw_parts_mut(bits.cast::<u8>(), argb.len());
        out.copy_from_slice(&argb_to_bgra(&argb));
        // The alpha channel decides; the mask only has to exist. Rows are 16-bit aligned.
        let mask_bits = vec![0u8; (size as usize).div_ceil(16) * 2 * size as usize];
        let mask = CreateBitmap(size, size, 1, 1, mask_bits.as_ptr().cast());
        let icon = CreateIconIndirect(&ICONINFO {
            fIcon: 1,
            xHotspot: 0,
            yHotspot: 0,
            hbmMask: mask,
            hbmColor: color,
        });
        DeleteObject(color);
        DeleteObject(mask);
        icon
    }
}

/// `render`'s ARGB bytes (big-endian, straight alpha) → a DIB's BGRA, which icons also
/// take with straight alpha.
fn argb_to_bgra(argb: &[u8]) -> Vec<u8> {
    argb.as_chunks::<4>()
        .0
        .iter()
        .flat_map(|[a, r, g, b]| [*b, *g, *r, *a])
        .collect()
}

fn wide(s: &str) -> Vec<u16> {
    s.encode_utf16().chain(Some(0)).collect()
}

/// Copy `s` into a fixed buffer, cut short if need be and always terminated.
fn copy_wide(buf: &mut [u16], s: &str) {
    let room = buf.len() - 1;
    let mut n = 0;
    for (slot, c) in buf.iter_mut().zip(s.encode_utf16().take(room)) {
        *slot = c;
        n += 1;
    }
    buf[n] = 0;
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn menu_items_show_their_keys_the_windows_way() {
        assert_eq!(menu_text("History", None), "History");
        assert_eq!(
            menu_text("Record", Some("Ctrl+Print")),
            "Record\tCtrl+Print"
        );
        assert_eq!(
            menu_text("Grab text", Some("Shift+Super+T")),
            "Grab text\tShift+Win+T"
        );
        assert_eq!(menu_text("A & B", None), "A && B");
    }

    #[test]
    fn icon_pixels_become_bgra() {
        assert_eq!(argb_to_bgra(&[0x80, 1, 2, 3]), [3, 2, 1, 0x80]);
    }

    #[test]
    fn long_tooltips_are_cut_and_terminated() {
        let mut buf = [1u16; 8];
        copy_wide(&mut buf, "Recap · Recording");
        assert_eq!(String::from_utf16_lossy(&buf[..7]), "Recap ·");
        assert_eq!(buf[7], 0);
        copy_wide(&mut buf, "Hi");
        assert_eq!(&buf[..3], &[b'H' as u16, b'i' as u16, 0]);
    }
}
