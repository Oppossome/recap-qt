//! Global shortcuts on X11 without the GlobalShortcuts portal (architecture §04 › X11):
//! `XGrabKey` on the root window.
//!
//! Each key is grabbed with every NumLock and CapsLock combination, so the locks don't stop
//! a shortcut. A `BadAccess` means another app owns the key: that shortcut is reported as
//! taken (Settings shows it) and stays unbound. Key presses are read on a thread of their
//! own; the grabs are changed from the async side on the same connection.

use std::sync::{Arc, Mutex};

use recap_core::settings::ShortcutAction;
use x11rb::connection::Connection;
use x11rb::errors::ReplyError;
use x11rb::protocol::ErrorKind;
use x11rb::protocol::Event;
use x11rb::protocol::xproto::{ConnectionExt as _, GrabMode, Keycode, Keysym, ModMask, Window};
use x11rb::rust_connection::RustConnection;

use crate::bridge::daemon::deliver;
use crate::command::Command;

/// The modifiers a shortcut can use; others (the locks, AltGr) don't change a match.
fn relevant() -> u16 {
    ModMask::SHIFT.bits() | ModMask::CONTROL.bits() | ModMask::M1.bits() | ModMask::M4.bits()
}

/// An X11 keysym for a Recap key name (`R`, `Print`, `F5`, `/`), as KeyRecorder.qml names
/// them.
pub fn keysym(key: &str) -> Option<Keysym> {
    let mut chars = key.chars();
    if let (Some(c), None) = (chars.next(), chars.next()) {
        // Latin-1 keysyms are the character itself; letters are bound lowercase.
        let c = c.to_ascii_lowercase();
        return (c.is_ascii_graphic()).then_some(c as Keysym);
    }
    if let Some(n) = key.strip_prefix('F').and_then(|n| n.parse::<u32>().ok())
        && (1..=35).contains(&n)
    {
        return Some(0xffbe + n - 1);
    }
    Some(match key {
        "Space" => 0x0020,
        "Print" => 0xff61,
        "Pause" => 0xff13,
        "ScrollLock" => 0xff14,
        "Insert" => 0xff63,
        "Home" => 0xff50,
        "End" => 0xff57,
        "Page_Up" => 0xff55,
        "Page_Down" => 0xff56,
        "Left" => 0xff51,
        "Up" => 0xff52,
        "Right" => 0xff53,
        "Down" => 0xff54,
        "Tab" => 0xff09,
        "Return" => 0xff0d,
        _ => return None,
    })
}

/// `Super+Shift+R` → (modifier mask, keysym).
pub fn parse(combo: &str) -> Option<(u16, Keysym)> {
    let (parts, key) = crate::shortcuts::split(combo);
    let mut mods = 0u16;
    for m in parts {
        mods |= match m {
            "Super" => ModMask::M4,
            "Ctrl" => ModMask::CONTROL,
            "Alt" => ModMask::M1,
            "Shift" => ModMask::SHIFT,
            _ => return None,
        }
        .bits();
    }
    Some((mods, keysym(key)?))
}

/// Every lock combination a grab must cover, from the NumLock modifier bit.
fn lock_variants(numlock: u16) -> [u16; 4] {
    let caps = ModMask::LOCK.bits();
    [0, caps, numlock, caps | numlock]
}

/// The keyboard as the X server maps it.
struct Keymap {
    min: Keycode,
    per: usize,
    syms: Vec<Keysym>,
    /// The modifier bit NumLock sets (usually Mod2).
    numlock: u16,
}

impl Keymap {
    fn read(conn: &RustConnection) -> Result<Self, String> {
        let setup = conn.setup();
        let (min, max) = (setup.min_keycode, setup.max_keycode);
        // Both asked for at once: one round trip.
        let map = conn
            .get_keyboard_mapping(min, max - min + 1)
            .map_err(|e| e.to_string())?;
        let mods = conn.get_modifier_mapping().map_err(|e| e.to_string())?;
        let map = map.reply().map_err(|e| e.to_string())?;
        let mut keymap = Self {
            min,
            per: map.keysyms_per_keycode.into(),
            syms: map.keysyms,
            numlock: ModMask::M2.bits(),
        };
        // Which of the eight modifiers holds a NumLock key.
        if let Ok(mods) = mods.reply()
            && let Some(code) = keymap.keycode(0xff7f)
        {
            let per = mods.keycodes.len() / 8;
            if per > 0
                && let Some(i) = mods.keycodes.chunks(per).position(|c| c.contains(&code))
            {
                keymap.numlock = 1 << i;
            }
        }
        Ok(keymap)
    }

    /// The keycode that types `sym`, preferring one where it needs no Shift.
    fn keycode(&self, sym: Keysym) -> Option<Keycode> {
        if self.per == 0 {
            return None;
        }
        for column in 0..self.per {
            if let Some(i) = self
                .syms
                .chunks(self.per)
                .position(|c| c.get(column) == Some(&sym))
            {
                return Keycode::try_from(i + self.min as usize).ok();
            }
        }
        None
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
struct Grab {
    action: ShortcutAction,
    keycode: Keycode,
    mods: u16,
}

/// Grabs the root window's keys and runs the actions they are bound to.
pub struct KeyGrabber {
    conn: Arc<RustConnection>,
    root: Window,
    keymap: Mutex<Keymap>,
    grabs: Arc<Mutex<Vec<Grab>>>,
    /// The keyboard mapping changed: the grabs must be made again.
    pub remapped: Arc<tokio::sync::Notify>,
}

impl KeyGrabber {
    /// `None` without an X display.
    pub fn connect() -> Option<Self> {
        let (conn, screen) = RustConnection::connect(None)
            .map_err(|e| eprintln!("recap: no X display for global shortcuts: {e}"))
            .ok()?;
        let root = conn.setup().roots[screen].root;
        let keymap = Keymap::read(&conn)
            .map_err(|e| eprintln!("recap: could not read the keyboard map: {e}"))
            .ok()?;
        let grabber = Self {
            conn: Arc::new(conn),
            root,
            keymap: Mutex::new(keymap),
            grabs: Arc::default(),
            remapped: Arc::default(),
        };
        grabber.listen();
        Some(grabber)
    }

    /// Read key presses until the connection closes.
    fn listen(&self) {
        let (conn, grabs, remapped) =
            (self.conn.clone(), self.grabs.clone(), self.remapped.clone());
        let spawned = std::thread::Builder::new()
            .name("recap-keys".into())
            .spawn(move || {
                let debug = std::env::var_os("RECAP_DEBUG").is_some();
                // Held keys repeat as a release and a press with the same timestamp.
                let mut last_release: Option<(Keycode, u32)> = None;
                loop {
                    let event = match conn.wait_for_event() {
                        Ok(e) => e,
                        Err(e) => {
                            eprintln!("recap: X11 shortcuts stopped: {e}");
                            return;
                        }
                    };
                    match event {
                        Event::KeyPress(k) => {
                            if debug {
                                eprintln!(
                                    "recap: key {} state {:#x}",
                                    k.detail,
                                    u16::from(k.state)
                                );
                            }
                            if last_release == Some((k.detail, k.time)) {
                                continue;
                            }
                            let state = u16::from(k.state) & relevant();
                            let action = lock(&grabs)
                                .iter()
                                .find(|g| g.keycode == k.detail && g.mods == state)
                                .map(|g| g.action);
                            if let Some(action) = action {
                                deliver(Command::for_shortcut(action));
                            }
                        }
                        Event::KeyRelease(k) => last_release = Some((k.detail, k.time)),
                        Event::MappingNotify(_) => remapped.notify_one(),
                        _ => {}
                    }
                }
            });
        if let Err(e) = spawned {
            eprintln!("recap: could not start the shortcut thread: {e}");
        }
    }

    /// Grab exactly `shortcuts` (none while paused). Returns the actions whose keys another
    /// app already holds.
    pub fn set(
        &self,
        shortcuts: &[(ShortcutAction, String)],
        reread_keymap: bool,
    ) -> Vec<ShortcutAction> {
        if reread_keymap && let Ok(k) = Keymap::read(&self.conn) {
            *lock(&self.keymap) = k;
        }
        let keymap = lock(&self.keymap);
        let variants = lock_variants(keymap.numlock);
        let conn = &*self.conn;
        let mut grabs = lock(&self.grabs);
        for g in grabs.drain(..) {
            for v in variants {
                let _ = conn.ungrab_key(g.keycode, self.root, (g.mods | v).into());
            }
        }
        // Every grab goes out first, then every answer is read: one round trip in all.
        let mut pending = Vec::new();
        for (action, combo) in shortcuts {
            let Some((mods, sym)) = parse(combo) else {
                eprintln!("recap: cannot grab {combo} on X11");
                continue;
            };
            let Some(keycode) = keymap.keycode(sym) else {
                eprintln!("recap: no key types {combo} on this keyboard");
                continue;
            };
            let cookies: Vec<_> = variants
                .iter()
                .filter_map(|v| {
                    let mask = (mods | v).into();
                    conn.grab_key(
                        true,
                        self.root,
                        mask,
                        keycode,
                        GrabMode::ASYNC,
                        GrabMode::ASYNC,
                    )
                    .ok()
                })
                .collect();
            pending.push((*action, combo, keycode, mods, cookies));
        }
        let mut taken = Vec::new();
        for (action, combo, keycode, mods, cookies) in pending {
            let refused = cookies.into_iter().any(|c| {
                matches!(c.check(), Err(ReplyError::X11Error(e)) if e.error_kind == ErrorKind::Access)
            });
            if refused {
                for v in variants {
                    let _ = conn.ungrab_key(keycode, self.root, (mods | v).into());
                }
                taken.push(action);
                continue;
            }
            if std::env::var_os("RECAP_DEBUG").is_some() {
                eprintln!(
                    "recap: shortcut {} → {combo} (keycode {keycode})",
                    action.label()
                );
            }
            grabs.push(Grab {
                action,
                keycode,
                mods,
            });
        }
        let _ = conn.flush();
        taken
    }
}

fn lock<T>(m: &Mutex<T>) -> std::sync::MutexGuard<'_, T> {
    m.lock().unwrap_or_else(|e| e.into_inner())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn recap_key_names_become_keysyms() {
        assert_eq!(keysym("R"), Some(0x72));
        assert_eq!(keysym("7"), Some(0x37));
        assert_eq!(keysym("/"), Some(0x2f));
        assert_eq!(keysym("F1"), Some(0xffbe));
        assert_eq!(keysym("F12"), Some(0xffc9));
        assert_eq!(keysym("Print"), Some(0xff61));
        assert_eq!(keysym("ScrollLock"), Some(0xff14));
        assert_eq!(keysym("Space"), Some(0x20));
        assert_eq!(keysym("é"), None);
        assert_eq!(keysym("Nope"), None);
    }

    #[test]
    fn combos_become_masks() {
        assert_eq!(
            parse("Super+Shift+R"),
            Some((ModMask::M4.bits() | ModMask::SHIFT.bits(), 0x72))
        );
        assert_eq!(parse("Print"), Some((0, 0xff61)));
        assert_eq!(parse("Ctrl+Alt+F5").map(|p| p.0), Some(4 | 8));
        assert_eq!(parse("Hyper+R"), None);
    }

    #[test]
    fn locks_are_covered() {
        assert_eq!(lock_variants(16), [0, 2, 16, 18]);
    }

    #[test]
    fn keycodes_prefer_the_unshifted_column() {
        // Keycodes 8, 9, 10 with two columns: 9 types '1'/'!', 10 types '!'.
        let k = Keymap {
            min: 8,
            per: 2,
            syms: vec![0x61, 0x41, 0x31, 0x21, 0x21, 0],
            numlock: 16,
        };
        assert_eq!(k.keycode(0x61), Some(8));
        assert_eq!(k.keycode(0x21), Some(10));
        assert_eq!(k.keycode(0x41), Some(8));
        assert_eq!(k.keycode(0xff61), None);
    }

    /// Against a real X server (CI runs it under Xvfb):
    /// `xvfb-run cargo test -p recap x11_live -- --ignored`
    ///
    /// A key another client grabbed first is reported as taken; the rest are grabbed, and
    /// released again when nothing is wanted.
    #[test]
    #[ignore = "needs an X server ($DISPLAY)"]
    fn x11_live_taken_keys() {
        let (other, screen) = RustConnection::connect(None).expect("an X server");
        let root = other.setup().roots[screen].root;
        let keymap = Keymap::read(&other).unwrap();
        let (mods, sym) = parse("Ctrl+Alt+F7").unwrap();
        let code = keymap.keycode(sym).expect("F7 on the keyboard");
        other
            .grab_key(
                true,
                root,
                mods.into(),
                code,
                GrabMode::ASYNC,
                GrabMode::ASYNC,
            )
            .unwrap()
            .check()
            .unwrap();

        let keys = KeyGrabber::connect().expect("connects");
        let wanted = [
            (ShortcutAction::Screenshot, "Ctrl+Alt+F7".to_owned()),
            (ShortcutAction::History, "Ctrl+Alt+F8".to_owned()),
        ];
        assert_eq!(keys.set(&wanted, false), [ShortcutAction::Screenshot]);
        assert_eq!(lock(&keys.grabs).len(), 1);

        // F8 is ours now: the other client is refused it.
        let f8 = keymap.keycode(parse("F8").unwrap().1).unwrap();
        let refused = other
            .grab_key(
                true,
                root,
                mods.into(),
                f8,
                GrabMode::ASYNC,
                GrabMode::ASYNC,
            )
            .unwrap()
            .check();
        assert!(
            matches!(refused, Err(ReplyError::X11Error(e)) if e.error_kind == ErrorKind::Access)
        );

        // Released: free for anyone.
        assert!(keys.set(&[], false).is_empty());
        other
            .grab_key(
                true,
                root,
                mods.into(),
                f8,
                GrabMode::ASYNC,
                GrabMode::ASYNC,
            )
            .unwrap()
            .check()
            .expect("F8 is free again");
    }
}
