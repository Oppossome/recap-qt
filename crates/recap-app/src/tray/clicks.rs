//! When a click in the tray menu is carried out (architecture §02 › Freezing after a tray
//! click).

use recap_core::sync::MutexExt;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use tokio::time::Instant;

use crate::command::Command;

/// How long after the menu closes a capture waits, so the panel has finished fading it out
/// and repainted without it.
const SETTLE: Duration = Duration::from_millis(300);
/// A capture is dispatched after this even if the panel never says the menu closed.
const CLOSE_TIMEOUT: Duration = Duration::from_millis(500);
/// A `closed` this recent counts for a click that arrives just after it.
const RECENT_CLOSE: Duration = Duration::from_millis(150);

/// Clicks waiting for the menu to close. Nothing here blocks: the tray library calls it on
/// its own tasks, inside the Tokio runtime.
#[derive(Clone)]
pub struct Clicks {
    waiting: Arc<Mutex<Waiting>>,
    deliver: Arc<dyn Fn(Command) + Send + Sync>,
}

#[derive(Default)]
struct Waiting {
    pending: Option<(Command, u64)>,
    next_token: u64,
    last_closed: Option<Instant>,
}

impl Clicks {
    pub fn new(deliver: impl Fn(Command) + Send + Sync + 'static) -> Self {
        Self {
            waiting: Arc::default(),
            deliver: Arc::new(deliver),
        }
    }

    pub fn deliver(&self, cmd: Command) {
        (self.deliver)(cmd);
    }

    fn deliver_after(&self, delay: Duration, cmd: Command) {
        let clicks = self.clone();
        tokio::spawn(async move {
            tokio::time::sleep(delay).await;
            clicks.deliver(cmd);
        });
    }

    /// Commands that freeze the screens wait for the menu to be gone from them; everything
    /// else runs at once.
    pub fn click(&self, cmd: Command) {
        if !cmd.freezes_screens() {
            self.deliver(cmd);
            return;
        }
        let mut w = self.waiting.locked();
        if w.last_closed.is_some_and(|t| t.elapsed() < RECENT_CLOSE) {
            w.last_closed = None;
            self.deliver_after(SETTLE, cmd);
            return;
        }
        w.next_token += 1;
        let token = w.next_token;
        w.pending = Some((cmd, token));
        let clicks = self.clone();
        tokio::spawn(async move {
            tokio::time::sleep(CLOSE_TIMEOUT).await;
            let mut w = clicks.waiting.locked();
            if w.pending.as_ref().is_some_and(|(_, t)| *t == token)
                && let Some((cmd, _)) = w.pending.take()
            {
                clicks.deliver(cmd);
            }
        });
    }

    /// The panel closed the menu.
    pub fn closed(&self) {
        let mut w = self.waiting.locked();
        match w.pending.take() {
            Some((cmd, _)) => self.deliver_after(SETTLE, cmd),
            None => w.last_closed = Some(Instant::now()),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use recap_core::settings::ShortcutAction;

    fn clicks() -> (Clicks, Arc<Mutex<Vec<Command>>>) {
        let out: Arc<Mutex<Vec<Command>>> = Arc::default();
        let sink = out.clone();
        (Clicks::new(move |cmd| sink.locked().push(cmd)), out)
    }

    fn capture() -> Command {
        Command::for_shortcut(ShortcutAction::Screenshot)
    }

    /// Nothing is delivered before `after` (ms) has passed, then `cmd` is.
    async fn arrives(out: &Mutex<Vec<Command>>, after: u64, cmd: Command) {
        tokio::time::sleep(Duration::from_millis(after - 1)).await;
        assert!(out.locked().is_empty(), "too early");
        tokio::time::sleep(Duration::from_millis(2)).await;
        assert_eq!(std::mem::take(&mut *out.locked()), [cmd]);
    }

    #[tokio::test(start_paused = true)]
    async fn a_capture_waits_for_the_menu_to_close_and_settle() {
        let (c, out) = clicks();
        c.click(capture());
        tokio::time::sleep(Duration::from_millis(100)).await;
        c.closed();
        arrives(&out, 300, capture()).await;
        // The timeout of that click finds nothing left to do.
        tokio::time::sleep(Duration::from_secs(1)).await;
        assert!(out.locked().is_empty());
    }

    #[tokio::test(start_paused = true)]
    async fn a_close_just_before_the_click_counts() {
        let (c, out) = clicks();
        c.closed();
        tokio::time::sleep(Duration::from_millis(100)).await;
        c.click(capture());
        arrives(&out, 300, capture()).await;
        // That close is used up: the next click waits again.
        c.click(capture());
        arrives(&out, 500, capture()).await;
    }

    #[tokio::test(start_paused = true)]
    async fn without_a_recent_close_a_capture_waits_for_the_timeout() {
        let (c, out) = clicks();
        c.closed();
        tokio::time::sleep(Duration::from_millis(200)).await;
        c.click(capture());
        arrives(&out, 500, capture()).await;
    }

    #[tokio::test(start_paused = true)]
    async fn other_commands_run_at_once() {
        let (c, out) = clicks();
        c.click(Command::Quit);
        assert_eq!(*out.locked(), [Command::Quit]);
    }
}
