//! KDE: KWin has no window-list call, but it runs scripts. On each freeze a small script
//! is loaded through `org.kde.kwin.Scripting`; it walks `workspace.stackingOrder` and
//! calls back over D-Bus with the windows, to a receiver this source serves on its own
//! session-bus connection (by unique name, so no well-known name is needed). The script
//! is unloaded again before returning.

use std::path::PathBuf;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Instant;

use recap_core::PxRect;
use serde_json::Value;
use tokio::sync::oneshot;

use super::{ListedWindow, WindowSource, remaining};
use crate::CaptureError;

const KWIN: &str = "org.kde.KWin";
const SCRIPTING_PATH: &str = "/Scripting";
const SCRIPTING: &str = "org.kde.kwin.Scripting";
const SCRIPT: &str = "org.kde.kwin.Script";
const RECEIVER_PATH: &str = "/org/recap/SnapWindows";

/// Runs inside KWin. Works with the KWin 6 API (`desktops`, `VirtualDesktop` objects) and
/// the KWin 5 one (`desktop` numbers). Topmost first.
const SCRIPT_SOURCE: &str = r#"(function () {
  var cur = workspace.currentDesktop;
  var act = workspace.currentActivity;
  function sameDesk(d) {
    return d === cur || (d && cur && d.id !== undefined && d.id === cur.id);
  }
  function onDesktop(w) {
    if (w.onAllDesktops) return true;
    if (w.desktops !== undefined) {
      for (var i = 0; i < w.desktops.length; i++) if (sameDesk(w.desktops[i])) return true;
      return false;
    }
    return w.desktop === cur || w.desktop === -1;
  }
  function onActivity(w) {
    var a = w.activities;
    if (!a || a.length === 0 || !act) return true;
    for (var i = 0; i < a.length; i++) if (a[i] === act) return true;
    return false;
  }
  var list = workspace.stackingOrder || [];
  var out = [];
  for (var i = list.length - 1; i >= 0; i--) {
    var w = list[i];
    if (!w || w.deleted || w.minimized || w.hidden) continue;
    if (!(w.normalWindow || w.dialog)) continue;
    if (!onDesktop(w) || !onActivity(w)) continue;
    var g = w.frameGeometry;
    out.push({ title: String(w.caption || ""), x: g.x, y: g.y, w: g.width, h: g.height });
  }
  callDBus("@SERVICE@", "@PATH@", "org.recap.SnapWindows", "Windows", "@TOKEN@", JSON.stringify(out));
})();
"#;

type Waiting = Arc<Mutex<Option<(String, oneshot::Sender<String>)>>>;

/// Where the script's answer arrives.
struct Receiver {
    waiting: Waiting,
}

#[zbus::interface(name = "org.recap.SnapWindows")]
impl Receiver {
    /// Only the answer to the request in progress is taken.
    fn windows(&self, token: &str, json: String) {
        let mut w = self.waiting.lock().unwrap_or_else(|e| e.into_inner());
        if w.as_ref().is_some_and(|(t, _)| t == token)
            && let Some((_, tx)) = w.take()
        {
            let _ = tx.send(json);
        }
    }
}

struct Bus {
    conn: zbus::Connection,
    waiting: Waiting,
}

pub struct KWinSource {
    runtime: tokio::runtime::Handle,
    bus: tokio::sync::OnceCell<Bus>,
    /// One listing at a time: the script file and plugin name are shared.
    busy: tokio::sync::Mutex<()>,
    next_token: AtomicU64,
}

impl KWinSource {
    pub fn new(runtime: tokio::runtime::Handle) -> Self {
        Self {
            runtime,
            bus: tokio::sync::OnceCell::new(),
            busy: tokio::sync::Mutex::new(()),
            next_token: AtomicU64::new(1),
        }
    }

    async fn bus(&self) -> Result<&Bus, CaptureError> {
        self.bus
            .get_or_try_init(|| async {
                let waiting = Waiting::default();
                let conn = zbus::connection::Builder::session()
                    .serve_at(
                        RECEIVER_PATH,
                        Receiver {
                            waiting: waiting.clone(),
                        },
                    )
                    .build()
                    .await
                    .map_err(dbus_error)?;
                Ok(Bus { conn, waiting })
            })
            .await
    }

    async fn list(&self, deadline: Instant) -> Result<Vec<ListedWindow>, CaptureError> {
        let _busy = self.busy.lock().await;
        let bus = self.bus().await?;
        let service = bus
            .conn
            .unique_name()
            .ok_or_else(|| CaptureError::Windows("no D-Bus name".into()))?
            .to_string();
        let token = format!(
            "{}-{}",
            std::process::id(),
            self.next_token.fetch_add(1, Ordering::Relaxed)
        );
        let (tx, rx) = oneshot::channel();
        *bus.waiting.lock().unwrap_or_else(|e| e.into_inner()) = Some((token.clone(), tx));

        let file = script_file()?;
        let source = SCRIPT_SOURCE
            .replace("@SERVICE@", &service)
            .replace("@PATH@", RECEIVER_PATH)
            .replace("@TOKEN@", &token);
        std::fs::write(&file, source)
            .map_err(|e| CaptureError::Windows(format!("{}: {e}", file.display())))?;
        let plugin = format!("recap-snap-{}", std::process::id());

        let ran =
            tokio::time::timeout(remaining(deadline)?, run_script(&bus.conn, &file, &plugin)).await;
        let answer = match ran {
            Ok(Ok(())) => tokio::time::timeout(remaining(deadline)?, rx)
                .await
                .map_err(|_| CaptureError::Windows("KWin did not answer in time".into()))
                .and_then(|r| r.map_err(|_| CaptureError::Windows("no answer".into()))),
            Ok(Err(e)) => Err(e),
            Err(_) => Err(CaptureError::Windows(
                "KWin did not run the script in time".into(),
            )),
        };
        // Always clean up, also after a timeout; KWin keeps a loaded script otherwise.
        *bus.waiting.lock().unwrap_or_else(|e| e.into_inner()) = None;
        let _ = tokio::time::timeout(
            std::time::Duration::from_millis(200),
            unload(&bus.conn, &plugin),
        )
        .await;
        let _ = std::fs::remove_file(&file);

        let json: Value =
            serde_json::from_str(&answer?).map_err(|e| CaptureError::Windows(e.to_string()))?;
        Ok(parse(&json))
    }
}

impl WindowSource for KWinSource {
    fn name(&self) -> &'static str {
        "kwin"
    }

    fn windows(&self, deadline: Instant) -> Result<Vec<ListedWindow>, CaptureError> {
        self.runtime.block_on(self.list(deadline))
    }
}

fn dbus_error(e: zbus::Error) -> CaptureError {
    CaptureError::Windows(format!("KWin: {e}"))
}

/// `$XDG_RUNTIME_DIR/recap/snap.js` (private to the user), or the temp dir.
fn script_file() -> Result<PathBuf, CaptureError> {
    use std::os::unix::fs::DirBuilderExt;
    let base = std::env::var_os("XDG_RUNTIME_DIR")
        .map(PathBuf::from)
        .unwrap_or_else(std::env::temp_dir);
    let dir = base.join("recap");
    std::fs::DirBuilder::new()
        .recursive(true)
        .mode(0o700)
        .create(&dir)
        .map_err(|e| CaptureError::Windows(format!("{}: {e}", dir.display())))?;
    Ok(dir.join(format!("snap-{}.js", std::process::id())))
}

async fn unload(conn: &zbus::Connection, plugin: &str) -> Result<bool, CaptureError> {
    conn.call_method(
        Some(KWIN),
        SCRIPTING_PATH,
        Some(SCRIPTING),
        "unloadScript",
        &(plugin,),
    )
    .await
    .map_err(dbus_error)?
    .body()
    .deserialize()
    .map_err(dbus_error)
}

async fn run_script(
    conn: &zbus::Connection,
    file: &std::path::Path,
    plugin: &str,
) -> Result<(), CaptureError> {
    // A script left over from a crash would make loadScript refuse the name.
    let _ = unload(conn, plugin).await;
    let id: i32 = conn
        .call_method(
            Some(KWIN),
            SCRIPTING_PATH,
            Some(SCRIPTING),
            "loadScript",
            &(file.to_string_lossy().as_ref(), plugin),
        )
        .await
        .map_err(dbus_error)?
        .body()
        .deserialize()
        .map_err(dbus_error)?;
    if id < 0 {
        return Err(CaptureError::Windows("KWin refused the script".into()));
    }
    // KWin 6 serves scripts at /Scripting/Script<id>, KWin 5 at /<id>.
    for path in [format!("/Scripting/Script{id}"), format!("/{id}")] {
        let ran = conn
            .call_method(Some(KWIN), path.as_str(), Some(SCRIPT), "run", &())
            .await;
        if ran.is_ok() {
            return Ok(());
        }
    }
    // Last resort: start every loaded script that is not running yet.
    conn.call_method(Some(KWIN), SCRIPTING_PATH, Some(SCRIPTING), "start", &())
        .await
        .map(|_| ())
        .map_err(dbus_error)
}

/// The script's answer: `[{title, x, y, w, h}]`, topmost first, logical coordinates
/// (KWin reports them as reals).
pub fn parse(json: &Value) -> Vec<ListedWindow> {
    json.as_array()
        .into_iter()
        .flatten()
        .filter_map(|w| {
            let n = |k| w.get(k)?.as_f64();
            let (x, y) = (n("x")?.round() as i32, n("y")?.round() as i32);
            let (r, b) = (
                (n("x")? + n("w")?).round() as i32,
                (n("y")? + n("h")?).round() as i32,
            );
            Some(ListedWindow {
                title: w["title"].as_str().unwrap_or_default().to_owned(),
                rect: PxRect::new(x, y, (r - x).max(0) as u32, (b - y).max(0) as u32),
            })
        })
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn answer_keeps_order_and_rounds_reals() {
        let w = parse(&json!([
            {"title": "Dolphin", "x": 10.5, "y": 20.0, "w": 800.0, "h": 600.25},
            {"title": "Konsole", "x": -5, "y": 0, "w": 640, "h": 480},
            {"title": "broken"}
        ]));
        assert_eq!(w.len(), 2);
        assert_eq!(w[0].title, "Dolphin");
        assert_eq!(w[0].rect, PxRect::new(11, 20, 800, 600));
        assert_eq!(w[1].rect, PxRect::new(-5, 0, 640, 480));
    }

    #[test]
    fn script_has_every_placeholder_filled() {
        let s = SCRIPT_SOURCE
            .replace("@SERVICE@", ":1.42")
            .replace("@PATH@", RECEIVER_PATH)
            .replace("@TOKEN@", "1-1");
        assert!(!s.contains('@'), "{s}");
        assert!(s.contains(r#"callDBus(":1.42", "/org/recap/SnapWindows""#));
    }

    /// Against the KWin of the session running the test. Read-only for the desktop: it
    /// loads and unloads one script. Run by hand on KDE:
    /// `cargo test -p recap-capture kwin_live -- --ignored --nocapture`.
    #[test]
    #[ignore]
    fn kwin_live() {
        let rt = tokio::runtime::Builder::new_multi_thread()
            .worker_threads(1)
            .enable_all()
            .build()
            .unwrap();
        let source = KWinSource::new(rt.handle().clone());
        for _ in 0..2 {
            let started = Instant::now();
            let w = source
                .windows(started + std::time::Duration::from_millis(500))
                .unwrap();
            eprintln!("{} windows in {:?}", w.len(), started.elapsed());
            for w in &w {
                eprintln!("  {:?} {:?}", w.rect, w.title);
            }
        }
    }
}
