//! Global shortcuts (Settings › Shortcuts), re-applied whenever they change (architecture
//! §04 › Settings store).
//!
//! Where the GlobalShortcuts portal exists (KDE, GNOME, Hyprland) the shortcuts are bound
//! through it: the desktop has the final say and may ask the user to confirm. Otherwise, on
//! Sway and Hyprland, they are bound in the compositor at runtime to run `recap <command>`,
//! and in an X11 session Recap grabs the keys itself (`XGrabKey`, [`crate::x11_keys`]).

use std::path::{Path, PathBuf};
use std::sync::Arc;

use futures_util::StreamExt;
use recap_core::settings::{Settings, ShortcutAction, Shortcuts};

use crate::APP_ID;
use crate::bridge::daemon::deliver;
use crate::command::Command;
use crate::context;

/// Stable portal ids (`recap-capture-menu`…).
fn portal_id(action: ShortcutAction) -> &'static str {
    match action {
        ShortcutAction::CaptureMenu => "capture-menu",
        ShortcutAction::Screenshot => "screenshot",
        ShortcutAction::Record => "record",
        ShortcutAction::GrabText => "grab-text",
        ShortcutAction::PickColour => "pick-colour",
        ShortcutAction::History => "history",
    }
}

/// `Super+Shift+R` → (`["Super", "Shift"]`, `"R"`).
pub(crate) fn split(combo: &str) -> (Vec<&str>, &str) {
    let mut parts: Vec<&str> = combo.split('+').collect();
    let key = parts.pop().unwrap_or_default();
    (parts, key)
}

/// An xkb keysym name for a Recap key name.
fn keysym(key: &str) -> String {
    match key {
        "ScrollLock" => "Scroll_Lock".into(),
        "Space" => "space".into(),
        k if k.chars().count() == 1 => k.to_lowercase(),
        k => k.into(),
    }
}

/// `Super+Shift+R` → `LOGO+SHIFT+r` (XDG "shortcuts" spec, used by the portal).
pub fn portal_trigger(combo: &str) -> String {
    let (mods, key) = split(combo);
    let mut out: Vec<String> = mods
        .iter()
        .map(|m| {
            match *m {
                "Super" => "LOGO",
                "Ctrl" => "CTRL",
                "Alt" => "ALT",
                _ => "SHIFT",
            }
            .to_owned()
        })
        .collect();
    out.push(keysym(key));
    out.join("+")
}

/// `Super+Shift+R` → `Mod4+Shift+r` (Sway `bindsym`).
pub fn sway_combo(combo: &str) -> String {
    let (mods, key) = split(combo);
    let mut out: Vec<String> = mods
        .iter()
        .map(|m| {
            match *m {
                "Super" => "Mod4",
                "Ctrl" => "Ctrl",
                "Alt" => "Mod1",
                _ => "Shift",
            }
            .to_owned()
        })
        .collect();
    out.push(keysym(key));
    out.join("+")
}

/// `Super+Shift+R` → `SUPER SHIFT, r` (Hyprland `bind`).
pub fn hyprland_combo(combo: &str) -> String {
    let (mods, key) = split(combo);
    let mods: Vec<String> = mods.iter().map(|m| m.to_uppercase()).collect();
    format!("{}, {}", mods.join(" "), keysym(key))
}

/// The command a compositor binding runs, quoted for `sh -c`.
fn shell_command(exe: &Path, cmd: &Command) -> String {
    let quote = |s: &str| format!("'{}'", s.replace('\'', r"'\''"));
    let mut parts = vec![quote(&exe.to_string_lossy())];
    parts.extend(cmd.cli_args().iter().map(|a| quote(a)));
    parts.join(" ")
}

fn bound(s: &Shortcuts) -> Vec<(ShortcutAction, String)> {
    ShortcutAction::ALL
        .into_iter()
        .filter_map(|a| Some((a, s.get(a)?.to_owned())))
        .collect()
}

/// While Settings records a shortcut, Recap's own bindings are released so the keys reach
/// the recorder (otherwise "Used by …" could never be seen: those keys are all bound).
static PAUSE: std::sync::OnceLock<tokio::sync::watch::Sender<bool>> = std::sync::OnceLock::new();

fn pause_tx() -> &'static tokio::sync::watch::Sender<bool> {
    PAUSE.get_or_init(|| tokio::sync::watch::channel(false).0)
}

/// Release (`true`) or restore (`false`) the global shortcuts. Any thread.
pub fn set_paused(paused: bool) {
    pause_tx().send_if_modified(|p| std::mem::replace(p, paused) != paused);
}

type Pause = tokio::sync::watch::Receiver<bool>;

/// Daemon start: bind now and re-bind whenever Settings › Shortcuts changes.
pub fn follow() {
    let ctx = context::get();
    let rx = ctx.settings.subscribe();
    let pause = pause_tx().subscribe();
    ctx.runtime.spawn(async move {
        match portal(rx.clone(), pause.clone()).await {
            Ok(()) => {}
            Err(e) => {
                if std::env::var_os("RECAP_DEBUG").is_some() {
                    eprintln!("recap: GlobalShortcuts portal unavailable ({e})");
                }
                if recap_capture::x11::is_session() {
                    x11(rx, pause).await;
                } else {
                    compositor(rx, pause).await;
                }
            }
        }
    });
}

/// The keys the desktop actually bound (GlobalShortcuts portal). The desktop has the final
/// say: KDE ignores preferred triggers after the first bind, and the user changes them in
/// its own dialog. `None` when Recap binds its own keys (Sway, Hyprland) or none are bound.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct SystemShortcuts {
    /// Each action with its trigger as the desktop describes it (`Meta+Shift+H`; empty: none).
    pub triggers: Vec<(ShortcutAction, String)>,
    /// The desktop can show its shortcut dialog for Recap (portal version 2).
    pub configurable: bool,
}

type SystemTx = tokio::sync::watch::Sender<Option<SystemShortcuts>>;
static SYSTEM: std::sync::OnceLock<SystemTx> = std::sync::OnceLock::new();
static CONFIGURE: tokio::sync::Notify = tokio::sync::Notify::const_new();

fn system_tx() -> &'static SystemTx {
    SYSTEM.get_or_init(|| tokio::sync::watch::channel(None).0)
}

/// Follow what the desktop bound (Settings shows it instead of Recap's preferred keys).
pub fn system() -> tokio::sync::watch::Receiver<Option<SystemShortcuts>> {
    system_tx().subscribe()
}

/// Open the desktop's own dialog for Recap's shortcuts. Any thread.
pub fn configure() {
    CONFIGURE.notify_one();
}

/// Merge reported shortcuts (all of them, or the changed ones) into what is shown.
fn publish(shortcuts: &[ashpd::desktop::global_shortcuts::Shortcut], configurable: bool) {
    system_tx().send_modify(|cur| {
        let mut next = cur.take().unwrap_or_default();
        next.configurable = configurable;
        for s in shortcuts {
            let Some(action) = ShortcutAction::ALL
                .into_iter()
                .find(|a| portal_id(*a) == s.id())
            else {
                continue;
            };
            let trigger = s.trigger_description().trim().to_owned();
            match next.triggers.iter_mut().find(|(a, _)| *a == action) {
                Some(slot) => slot.1 = trigger,
                None => next.triggers.push((action, trigger)),
            }
        }
        *cur = Some(next);
    });
}

type Rx = tokio::sync::watch::Receiver<Arc<Settings>>;

/// Bind through the portal. Returns an error only if the portal cannot be used at all.
async fn portal(mut rx: Rx, mut pause: Pause) -> Result<(), ashpd::Error> {
    use ashpd::desktop::global_shortcuts::{GlobalShortcuts, NewShortcut};

    if let Ok(id) = ashpd::AppID::try_from(APP_ID)
        && let Err(e) = ashpd::register_host_app(id).await
        && std::env::var_os("RECAP_DEBUG").is_some()
    {
        eprintln!("recap: could not register with the portals: {e}");
    }
    let portal = GlobalShortcuts::new().await?;
    let mut activated = portal.receive_activated().await?;
    // The user changed a key in the desktop's settings or dialog.
    let mut changed = portal.receive_shortcuts_changed().await?;
    let configurable = portal.version() >= 2;
    loop {
        // Paused: no session, so the keys go to the focused window.
        while *pause.borrow_and_update() {
            if pause.changed().await.is_err() {
                return Ok(());
            }
        }
        let shortcuts = rx.borrow_and_update().shortcuts.clone();
        let session = portal.create_session(Default::default()).await?;
        // Every action is offered, set or not, so the desktop's own settings can bind it.
        let list: Vec<NewShortcut> = ShortcutAction::ALL
            .into_iter()
            .map(|a| {
                let trigger = shortcuts.get(a).map(portal_trigger);
                NewShortcut::new(portal_id(a), a.label()).preferred_trigger(trigger.as_deref())
            })
            .collect();
        match portal
            .bind_shortcuts(&session, &list, None, Default::default())
            .await
            .and_then(|r| r.response())
        {
            Ok(bound) => {
                for s in bound.shortcuts() {
                    if std::env::var_os("RECAP_DEBUG").is_some() {
                        eprintln!("recap: shortcut {} → {}", s.id(), s.trigger_description());
                    }
                }
                publish(bound.shortcuts(), configurable);
            }
            // E.g. the user dismissed the desktop's dialog: shortcuts stay as they were.
            Err(e) => eprintln!("recap: global shortcuts were not bound: {e}"),
        }
        loop {
            tokio::select! {
                a = activated.next() => {
                    let Some(a) = a else { return Ok(()) };
                    if let Some(action) = ShortcutAction::ALL
                        .into_iter()
                        .find(|x| portal_id(*x) == a.shortcut_id())
                    {
                        deliver(Command::for_shortcut(action));
                    }
                }
                c = changed.next() => {
                    let Some(c) = c else { return Ok(()) };
                    publish(c.shortcuts(), configurable);
                }
                () = CONFIGURE.notified() => {
                    if let Err(e) = portal
                        .configure_shortcuts(&session, None, Default::default())
                        .await
                    {
                        eprintln!("recap: could not open the desktop's shortcut settings: {e}");
                    }
                }
                r = rx.changed() => {
                    if r.is_err() {
                        return Ok(());
                    }
                    if rx.borrow().shortcuts != shortcuts {
                        break;
                    }
                }
                r = pause.changed() => {
                    if r.is_err() {
                        return Ok(());
                    }
                    if *pause.borrow() {
                        break;
                    }
                }
            }
        }
        let _ = session.close().await;
    }
}

type TakenTx = tokio::sync::watch::Sender<Vec<ShortcutAction>>;
static TAKEN: std::sync::OnceLock<TakenTx> = std::sync::OnceLock::new();

fn taken_tx() -> &'static TakenTx {
    TAKEN.get_or_init(|| tokio::sync::watch::channel(Vec::new()).0)
}

/// Shortcuts another app already holds, so Recap could not bind them (X11: the key grab
/// was refused). Empty elsewhere.
pub fn taken() -> tokio::sync::watch::Receiver<Vec<ShortcutAction>> {
    taken_tx().subscribe()
}

/// X11 without the portal: grab the keys on the root window, again whenever Settings ›
/// Shortcuts or the keyboard layout changes.
async fn x11(mut rx: Rx, mut pause: Pause) {
    let keys = match tokio::task::spawn_blocking(crate::x11_keys::KeyGrabber::connect).await {
        Ok(Some(k)) => k,
        _ => return,
    };
    let remapped = keys.remapped.clone();
    let mut current: Option<Vec<(ShortcutAction, String)>> = None;
    let mut reread = false;
    loop {
        let shortcuts = rx.borrow_and_update().shortcuts.clone();
        let paused = *pause.borrow_and_update();
        let wanted = if paused {
            Vec::new()
        } else {
            bound(&shortcuts)
        };
        if reread || current.as_ref() != Some(&wanted) {
            // A few round trips to the local X server.
            let taken = keys.set(&wanted, reread);
            for a in &taken {
                eprintln!(
                    "recap: {} is taken by another app; choose other keys in Settings",
                    a.label()
                );
            }
            // While Settings records a key nothing is grabbed: keep showing what was taken.
            if !paused {
                taken_tx().send_replace(taken);
            }
            current = Some(wanted);
            reread = false;
        }
        tokio::select! {
            r = rx.changed() => if r.is_err() { break },
            r = pause.changed() => if r.is_err() { break },
            () = remapped.notified() => reread = true,
        }
    }
}

enum Compositor {
    Sway,
    Hyprland,
}

/// Sway and Hyprland take bindings at runtime; others (KDE) go through the portal only.
fn detect() -> Option<Compositor> {
    use recap_capture::windows::Desktop;
    match recap_capture::windows::detect()? {
        Desktop::Sway => Some(Compositor::Sway),
        Desktop::Hyprland => Some(Compositor::Hyprland),
        Desktop::Kde => None,
    }
}

type ManualTx = tokio::sync::watch::Sender<Option<String>>;
static MANUAL: std::sync::OnceLock<ManualTx> = std::sync::OnceLock::new();

fn manual_tx() -> &'static ManualTx {
    MANUAL.get_or_init(|| tokio::sync::watch::channel(None).0)
}

/// Lines for the user to add to their compositor config, where Recap cannot bind keys
/// itself (the Flatpak on Sway: no socket, no `swaymsg`). `None` otherwise.
pub fn manual() -> tokio::sync::watch::Receiver<Option<String>> {
    manual_tx().subscribe()
}

/// The config lines that bind `shortcuts` to run `command <args>`.
fn config_lines(kind: &Compositor, shortcuts: &Shortcuts, command: &str) -> String {
    bound(shortcuts)
        .into_iter()
        .map(|(action, combo)| {
            let run = format!(
                "{command} {}",
                Command::for_shortcut(action).cli_args().join(" ")
            );
            match kind {
                Compositor::Sway => {
                    format!("bindsym --no-repeat {} exec {run}", sway_combo(&combo))
                }
                Compositor::Hyprland => {
                    format!("bind = {}, exec, {run}", hyprland_combo(&combo))
                }
            }
        })
        .collect::<Vec<_>>()
        .join("\n")
}

/// Bind in the compositor (Sway, Hyprland): each shortcut runs `recap <command>`.
async fn compositor(mut rx: Rx, mut pause: Pause) {
    let Some(kind) = detect() else {
        eprintln!("recap: no way to bind global shortcuts on this desktop");
        return;
    };
    if crate::install::get() == crate::install::Install::Flatpak {
        // The sandbox has no compositor socket and no swaymsg/hyprctl: show the lines
        // instead, kept current with Settings › Shortcuts.
        let command = crate::install::host_command();
        loop {
            let lines = config_lines(&kind, &rx.borrow_and_update().shortcuts, &command);
            manual_tx().send_replace(Some(lines));
            if rx.changed().await.is_err() {
                return;
            }
        }
    }
    let exe: PathBuf = match crate::install::exec() {
        Some(e) => e,
        None => return,
    };
    let mut current: Vec<(ShortcutAction, String)> = Vec::new();
    loop {
        let shortcuts = rx.borrow_and_update().shortcuts.clone();
        let wanted = if *pause.borrow_and_update() {
            Vec::new()
        } else {
            bound(&shortcuts)
        };
        if wanted != current {
            for (_, combo) in &current {
                run(&kind, &unbind_args(&kind, combo)).await;
            }
            for (action, combo) in &wanted {
                let cmd = shell_command(&exe, &Command::for_shortcut(*action));
                run(&kind, &bind_args(&kind, combo, &cmd)).await;
            }
            current = wanted;
        }
        let closed = tokio::select! {
            r = rx.changed() => r.is_err(),
            r = pause.changed() => r.is_err(),
        };
        if closed {
            break;
        }
    }
}

fn bind_args(kind: &Compositor, combo: &str, cmd: &str) -> Vec<String> {
    match kind {
        // `--`: the rest is a sway command, not swaymsg options.
        Compositor::Sway => vec![
            "--".into(),
            "bindsym".into(),
            "--no-repeat".into(),
            sway_combo(combo),
            "exec".into(),
            cmd.into(),
        ],
        Compositor::Hyprland => vec![
            "keyword".into(),
            "bind".into(),
            format!("{}, exec, {cmd}", hyprland_combo(combo)),
        ],
    }
}

fn unbind_args(kind: &Compositor, combo: &str) -> Vec<String> {
    match kind {
        Compositor::Sway => vec!["--".into(), "unbindsym".into(), sway_combo(combo)],
        Compositor::Hyprland => vec!["keyword".into(), "unbind".into(), hyprland_combo(combo)],
    }
}

async fn run(kind: &Compositor, args: &[String]) {
    let program = match kind {
        Compositor::Sway => "swaymsg",
        Compositor::Hyprland => "hyprctl",
    };
    match tokio::process::Command::new(program)
        .args(args)
        .output()
        .await
    {
        Ok(out) if out.status.success() => {}
        Ok(out) => eprintln!(
            "recap: {program} {}: {}",
            args.join(" "),
            String::from_utf8_lossy(if out.stdout.is_empty() {
                &out.stderr
            } else {
                &out.stdout
            })
            .trim()
        ),
        Err(e) => eprintln!("recap: could not run {program}: {e}"),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// The desktop keeps the user's bindings under these ids: a renamed one is unbound.
    #[test]
    fn portal_ids_are_stable() {
        let ids: Vec<&str> = ShortcutAction::ALL.into_iter().map(portal_id).collect();
        assert_eq!(
            ids,
            [
                "capture-menu",
                "screenshot",
                "record",
                "grab-text",
                "pick-colour",
                "history"
            ]
        );
    }

    #[test]
    fn triggers() {
        assert_eq!(portal_trigger("Super+Shift+R"), "LOGO+SHIFT+r");
        assert_eq!(portal_trigger("Print"), "Print");
        assert_eq!(
            portal_trigger("Ctrl+Alt+ScrollLock"),
            "CTRL+ALT+Scroll_Lock"
        );
        assert_eq!(sway_combo("Super+Shift+R"), "Mod4+Shift+r");
        assert_eq!(sway_combo("Alt+F5"), "Mod1+F5");
        assert_eq!(hyprland_combo("Super+Shift+R"), "SUPER SHIFT, r");
        assert_eq!(hyprland_combo("Print"), ", Print");
    }

    #[test]
    fn bindings_run_the_cli() {
        let cmd = shell_command(
            Path::new("/home/a b/recap"),
            &Command::for_shortcut(ShortcutAction::GrabText),
        );
        assert_eq!(cmd, "'/home/a b/recap' 'text'");
        let unset = Shortcuts {
            record: None,
            ..Shortcuts::default()
        };
        let actions: Vec<ShortcutAction> = bound(&unset).into_iter().map(|(a, _)| a).collect();
        assert!(
            !actions.contains(&ShortcutAction::Record),
            "unset: not bound"
        );
        let defaults = ShortcutAction::ALL
            .into_iter()
            .filter(|a| *a != ShortcutAction::Record && Shortcuts::default().get(*a).is_some());
        assert!(defaults.into_iter().all(|a| actions.contains(&a)));
    }

    #[test]
    fn config_lines_for_the_flatpak() {
        let s = Shortcuts {
            record: None,
            grab_text: None,
            pick_colour: None,
            history: None,
            ..Shortcuts::default()
        };
        let cmd = "flatpak run org.recap.Recap";
        assert_eq!(
            config_lines(&Compositor::Sway, &s, cmd),
            "bindsym --no-repeat Print exec flatpak run org.recap.Recap capture\n\
             bindsym --no-repeat Shift+Print exec flatpak run org.recap.Recap screenshot"
        );
        assert_eq!(
            config_lines(&Compositor::Hyprland, &s, cmd).lines().next(),
            Some("bind = , Print, exec, flatpak run org.recap.Recap capture")
        );
    }
}
