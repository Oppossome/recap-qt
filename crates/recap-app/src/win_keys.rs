//! Global shortcuts on Windows: `RegisterHotKey` (docs/03-windows §07).
//!
//! A hot key belongs to the thread that registered it, and Windows posts `WM_HOTKEY` to that
//! thread's queue. So one thread of our own registers the keys and runs the message loop;
//! the async side hands it the wanted shortcuts and waits for the ones that were refused.
//! A refusal means another app holds the keys: Settings shows them as taken. So does Print
//! alone while Windows gives that key to Snipping Tool.

use std::sync::mpsc;

use recap_core::settings::ShortcutAction;
use windows_sys::Win32::Foundation::ERROR_SUCCESS;
use windows_sys::Win32::System::Registry::{
    HKEY, HKEY_CURRENT_USER, HKEY_LOCAL_MACHINE, RRF_RT_REG_DWORD, RRF_RT_REG_SZ, RegGetValueW,
};
use windows_sys::Win32::System::Threading::GetCurrentThreadId;
use windows_sys::Win32::UI::Input::KeyboardAndMouse::{
    HOT_KEY_MODIFIERS, MOD_ALT, MOD_CONTROL, MOD_NOREPEAT, MOD_SHIFT, MOD_WIN, RegisterHotKey,
    UnregisterHotKey, VkKeyScanW,
};
use windows_sys::Win32::UI::WindowsAndMessaging::{
    GetMessageW, MSG, PM_NOREMOVE, PeekMessageW, PostThreadMessageW, WM_APP, WM_HOTKEY,
};

use crate::bridge::daemon::deliver;
use crate::command::Command;

/// A virtual-key code for a Recap key name (`R`, `Print`, `F5`, `/`), as KeyRecorder.qml
/// names them. Punctuation depends on the keyboard layout.
pub fn vk(key: &str) -> Option<u32> {
    let mut chars = key.chars();
    if let (Some(c), None) = (chars.next(), chars.next()) {
        if c.is_ascii_alphanumeric() {
            // Letters and digits are their own codes (uppercase).
            return Some(c.to_ascii_uppercase() as u32);
        }
        if !c.is_ascii_graphic() {
            return None;
        }
        // The low byte is the key; the high byte the Shift state it needs, which the
        // shortcut's own modifiers decide.
        let scan = unsafe { VkKeyScanW(c as u16) };
        return (scan != -1).then_some((scan as u16 & 0xff) as u32);
    }
    if let Some(n) = key.strip_prefix('F').and_then(|n| n.parse::<u32>().ok())
        && (1..=24).contains(&n)
    {
        return Some(0x70 + n - 1);
    }
    Some(match key {
        "Space" => 0x20,
        "Print" => 0x2c,
        "Pause" => 0x13,
        "ScrollLock" => 0x91,
        "Insert" => 0x2d,
        "Home" => 0x24,
        "End" => 0x23,
        "Page_Up" => 0x21,
        "Page_Down" => 0x22,
        "Left" => 0x25,
        "Up" => 0x26,
        "Right" => 0x27,
        "Down" => 0x28,
        "Tab" => 0x09,
        "Return" => 0x0d,
        _ => return None,
    })
}

/// `Ctrl+Shift+Print` → (modifiers, virtual key). Held keys don't repeat the shortcut.
pub fn parse(combo: &str) -> Option<(HOT_KEY_MODIFIERS, u32)> {
    let (parts, key) = crate::shortcuts::split(combo);
    let mut mods = MOD_NOREPEAT;
    for m in parts {
        mods |= match m {
            "Super" => MOD_WIN,
            "Ctrl" => MOD_CONTROL,
            "Alt" => MOD_ALT,
            "Shift" => MOD_SHIFT,
            _ => return None,
        };
    }
    Some((mods, vk(key)?))
}

/// Asks the hot-key thread to register its new list.
const WM_RECAP_SET: u32 = WM_APP + 1;

type Request = (
    Vec<(ShortcutAction, String)>,
    mpsc::Sender<Vec<ShortcutAction>>,
);

/// The hot-key thread.
pub struct HotKeys {
    thread: u32,
    requests: mpsc::Sender<Request>,
}

impl HotKeys {
    /// Start the thread. `None` if it could not start.
    pub fn start() -> Option<Self> {
        let (requests, inbox) = mpsc::channel::<Request>();
        let (ready_tx, ready) = mpsc::channel();
        std::thread::Builder::new()
            .name("recap-hotkeys".into())
            .spawn(move || {
                let mut msg: MSG = unsafe { std::mem::zeroed() };
                // Create the queue before anyone posts to it.
                unsafe { PeekMessageW(&mut msg, std::ptr::null_mut(), 0, 0, PM_NOREMOVE) };
                let _ = ready_tx.send(unsafe { GetCurrentThreadId() });
                let mut bound: Vec<ShortcutAction> = Vec::new();
                while unsafe { GetMessageW(&mut msg, std::ptr::null_mut(), 0, 0) } > 0 {
                    match msg.message {
                        WM_HOTKEY => {
                            if let Some(a) = bound.get(msg.wParam.wrapping_sub(1)) {
                                deliver(Command::for_shortcut(*a));
                            }
                        }
                        WM_RECAP_SET => {
                            // Only the latest list matters.
                            let Some((wanted, reply)) = inbox.try_iter().last() else {
                                continue;
                            };
                            let taken = set(&mut bound, &wanted);
                            let _ = reply.send(taken);
                        }
                        _ => {}
                    }
                }
            })
            .ok()?;
        let thread = ready.recv().ok()?;
        Some(Self { thread, requests })
    }

    /// Bind exactly `wanted`, releasing the rest. Returns the actions whose keys another app
    /// holds (or that Windows cannot bind). Blocks for a moment.
    pub fn set(&self, wanted: &[(ShortcutAction, String)]) -> Vec<ShortcutAction> {
        let (reply, answer) = mpsc::channel();
        if self.requests.send((wanted.to_vec(), reply)).is_err()
            || unsafe { PostThreadMessageW(self.thread, WM_RECAP_SET, 0, 0) } == 0
        {
            return Vec::new();
        }
        answer.recv().unwrap_or_default()
    }
}

/// On the hot-key thread: hot key `i + 1` is `bound[i]`.
fn set(
    bound: &mut Vec<ShortcutAction>,
    wanted: &[(ShortcutAction, String)],
) -> Vec<ShortcutAction> {
    for id in 1..=bound.len() {
        unsafe { UnregisterHotKey(std::ptr::null_mut(), id as i32) };
    }
    bound.clear();
    let mut taken = Vec::new();
    for (action, combo) in wanted {
        let Some((mods, key)) = parse(combo) else {
            eprintln!("recap: {combo} cannot be a shortcut on Windows");
            taken.push(*action);
            continue;
        };
        let id = bound.len() as i32 + 1;
        if unsafe { RegisterHotKey(std::ptr::null_mut(), id, mods, key) } == 0 {
            taken.push(*action);
        } else {
            bound.push(*action);
            // Windows lets us register Print but gives the key to Snipping Tool, which
            // reads it lower down. Still bound, so it works as soon as that is turned off.
            if mods == MOD_NOREPEAT && key == VK_PRINT && snipping_tool_has_print() {
                taken.push(*action);
            }
        }
        if std::env::var_os("RECAP_DEBUG").is_some() {
            let got = if taken.last() == Some(action) {
                "taken"
            } else {
                "bound"
            };
            eprintln!("recap: shortcut {} ({combo}) {got}", action.label());
        }
    }
    taken
}

const VK_PRINT: u32 = 0x2c;

/// Settings › Accessibility › Keyboard › "Use the Print screen key to open screen capture".
/// Unset, it is on from Windows 11 (build 22000) and off before.
fn snipping_tool_has_print() -> bool {
    let set = registry_dword(
        HKEY_CURRENT_USER,
        r"Control Panel\Keyboard",
        "PrintScreenKeyForSnippingEnabled",
    );
    snipping_default(set, windows_build())
}

fn snipping_default(set: Option<u32>, build: Option<u32>) -> bool {
    match set {
        Some(v) => v != 0,
        None => build.is_some_and(|b| b >= 22000),
    }
}

fn windows_build() -> Option<u32> {
    let mut buf = [0u16; 32];
    let mut size = std::mem::size_of_val(&buf) as u32;
    let status = unsafe {
        RegGetValueW(
            HKEY_LOCAL_MACHINE,
            wide(r"SOFTWARE\Microsoft\Windows NT\CurrentVersion").as_ptr(),
            wide("CurrentBuildNumber").as_ptr(),
            RRF_RT_REG_SZ,
            std::ptr::null_mut(),
            buf.as_mut_ptr().cast(),
            &mut size,
        )
    };
    if status != ERROR_SUCCESS {
        return None;
    }
    let len = buf.iter().position(|c| *c == 0).unwrap_or(buf.len());
    String::from_utf16_lossy(&buf[..len]).trim().parse().ok()
}

fn registry_dword(root: HKEY, key: &str, value: &str) -> Option<u32> {
    let mut data = 0u32;
    let mut size = 4u32;
    let status = unsafe {
        RegGetValueW(
            root,
            wide(key).as_ptr(),
            wide(value).as_ptr(),
            RRF_RT_REG_DWORD,
            std::ptr::null_mut(),
            (&raw mut data).cast(),
            &mut size,
        )
    };
    (status == ERROR_SUCCESS).then_some(data)
}

fn wide(s: &str) -> Vec<u16> {
    s.encode_utf16().chain(Some(0)).collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn key_names_become_virtual_keys() {
        assert_eq!(vk("R"), Some(0x52));
        assert_eq!(vk("r"), Some(0x52));
        assert_eq!(vk("7"), Some(0x37));
        assert_eq!(vk("F1"), Some(0x70));
        assert_eq!(vk("F24"), Some(0x87));
        assert_eq!(vk("F25"), None);
        assert_eq!(vk("Print"), Some(0x2c));
        assert_eq!(vk("Page_Down"), Some(0x22));
        assert_eq!(vk("ScrollLock"), Some(0x91));
        assert_eq!(vk("Return"), Some(0x0d));
        assert_eq!(vk("Hyper"), None);
        assert_eq!(vk("é"), None);
        // Punctuation goes through the layout; every layout has some key for these.
        assert!(vk("/").is_some() || vk("-").is_some());
    }

    #[test]
    fn snipping_tool_has_print_unless_turned_off() {
        assert!(snipping_default(Some(1), Some(19045)));
        assert!(!snipping_default(Some(0), Some(26100)));
        assert!(snipping_default(None, Some(22000)), "Windows 11 default");
        assert!(!snipping_default(None, Some(19045)), "Windows 10 default");
        assert!(!snipping_default(None, None));
        assert!(windows_build().is_some_and(|b| b >= 10240));
    }

    #[test]
    fn combos_parse() {
        assert_eq!(
            parse("Ctrl+Shift+Print"),
            Some((MOD_CONTROL | MOD_SHIFT | MOD_NOREPEAT, 0x2c))
        );
        assert_eq!(
            parse("Super+Alt+H"),
            Some((MOD_WIN | MOD_ALT | MOD_NOREPEAT, 0x48))
        );
        assert_eq!(parse("Print"), Some((MOD_NOREPEAT, 0x2c)));
        assert_eq!(parse("Meta+H"), None);
        assert_eq!(parse("Ctrl+Nope"), None);
    }

    /// Registers real hot keys, so it is ignored by default:
    /// `cargo test -p recap win_keys -- --ignored`.
    #[test]
    #[ignore]
    fn win32_live_taken_keys_are_reported() {
        // Another "app" (a thread of ours) holds a combo nobody else uses.
        let combo = "Ctrl+Alt+Shift+F9";
        let (mods, key) = parse(combo).unwrap();
        let (held_tx, held) = mpsc::channel();
        let (done_tx, done) = mpsc::channel::<()>();
        let holder = std::thread::spawn(move || {
            let ok = unsafe { RegisterHotKey(std::ptr::null_mut(), 1, mods, key) } != 0;
            held_tx.send(ok).unwrap();
            let _ = done.recv();
            unsafe { UnregisterHotKey(std::ptr::null_mut(), 1) };
        });
        assert!(held.recv().unwrap(), "{combo} is free");

        let keys = HotKeys::start().unwrap();
        let free = (ShortcutAction::History, "Ctrl+Alt+Shift+F10".to_owned());
        let held_combo = (ShortcutAction::PickColour, combo.to_owned());
        assert_eq!(
            keys.set(&[free.clone(), held_combo.clone()]),
            [ShortcutAction::PickColour]
        );
        // Ours can be bound again (released first), and released for good.
        assert_eq!(keys.set(std::slice::from_ref(&free)), []);
        assert_eq!(keys.set(&[]), []);

        done_tx.send(()).unwrap();
        holder.join().unwrap();
        assert_eq!(keys.set(&[held_combo]), [], "free once the holder let go");
        keys.set(&[]);
    }
}
