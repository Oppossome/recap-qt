//! Global shortcuts on Windows: Recap registers its own hot keys ([`crate::win_keys`]).

use recap_core::settings::ShortcutAction;

use super::{Pause, Rx, bound, pause_tx, taken_tx};
use crate::context;
use crate::win_keys::HotKeys;

/// Daemon start: bind now and re-bind whenever Settings › Shortcuts changes.
pub fn follow() {
    let ctx = context::get();
    let rx = ctx.settings.subscribe();
    let pause = pause_tx().subscribe();
    ctx.runtime.spawn(hot_keys(rx, pause));
}

async fn hot_keys(mut rx: Rx, mut pause: Pause) {
    let Some(keys) = HotKeys::start().map(std::sync::Arc::new) else {
        eprintln!("recap: global shortcuts could not start");
        return;
    };
    let mut current: Option<Vec<(ShortcutAction, String)>> = None;
    loop {
        let shortcuts = rx.borrow_and_update().shortcuts.clone();
        let paused = *pause.borrow_and_update();
        let wanted = if paused {
            Vec::new()
        } else {
            bound(&shortcuts)
        };
        if current.as_ref() != Some(&wanted) {
            let k = keys.clone();
            let list = wanted.clone();
            let taken = tokio::task::spawn_blocking(move || k.set(&list))
                .await
                .unwrap_or_default();
            for a in &taken {
                eprintln!(
                    "recap: {} is taken by another app; choose other keys in Settings",
                    a.label()
                );
            }
            // While Settings records a key nothing is bound: keep showing what was taken.
            if !paused {
                taken_tx().send_replace(taken);
            }
            current = Some(wanted);
        }
        tokio::select! {
            r = rx.changed() => if r.is_err() { break },
            r = pause.changed() => if r.is_err() { break },
        }
    }
}
