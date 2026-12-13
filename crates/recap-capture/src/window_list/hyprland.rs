//! Hyprland: the request socket, `j/clients` and `j/monitors`. Spoken directly rather than
//! by running `hyprctl`, because the list is read on every freeze.

use std::io::{Read, Write};
use std::os::unix::net::UnixStream;
use std::path::PathBuf;
use std::time::Instant;

use recap_core::PxRect;
use serde_json::Value;

use super::{ListedWindow, WindowSource, remaining};
use crate::CaptureError;

pub struct HyprlandSource {
    socket: PathBuf,
}

impl HyprlandSource {
    /// `$XDG_RUNTIME_DIR/hypr/<sig>/.socket.sock` (Hyprland 0.40+), else the old `/tmp` one.
    pub fn from_env() -> Option<Self> {
        let sig = std::env::var("HYPRLAND_INSTANCE_SIGNATURE").ok()?;
        let runtime = std::env::var_os("XDG_RUNTIME_DIR").map(|d| {
            PathBuf::from(d)
                .join("hypr")
                .join(&sig)
                .join(".socket.sock")
        });
        let socket = runtime
            .filter(|p| p.exists())
            .unwrap_or_else(|| PathBuf::from("/tmp/hypr").join(&sig).join(".socket.sock"));
        Some(Self { socket })
    }

    /// One request; Hyprland answers and closes the connection.
    fn request(&self, command: &str, deadline: Instant) -> Result<Value, CaptureError> {
        let io = |e: std::io::Error| CaptureError::Windows(format!("Hyprland IPC: {e}"));
        let mut s = UnixStream::connect(&self.socket).map_err(io)?;
        s.set_write_timeout(Some(remaining(deadline)?))
            .map_err(io)?;
        s.write_all(command.as_bytes()).map_err(io)?;
        s.set_read_timeout(Some(remaining(deadline)?)).map_err(io)?;
        let mut body = Vec::new();
        s.read_to_end(&mut body).map_err(io)?;
        serde_json::from_slice(&body).map_err(|e| CaptureError::Windows(e.to_string()))
    }
}

impl WindowSource for HyprlandSource {
    fn name(&self) -> &'static str {
        "hyprland"
    }

    fn windows(&self, deadline: Instant) -> Result<Vec<ListedWindow>, CaptureError> {
        let monitors = self.request("j/monitors", deadline)?;
        let clients = self.request("j/clients", deadline)?;
        Ok(parse(&clients, &monitors))
    }
}

/// Fullscreen and `fullscreen` are a bool in older Hyprland, a mode number in newer.
fn truthy(v: &Value) -> bool {
    v.as_bool().unwrap_or_else(|| v.as_i64().unwrap_or(0) != 0)
}

/// Mapped, unhidden clients on a workspace some monitor shows (or pinned), topmost first:
/// fullscreen, then floating, then tiled; most recently focused first within each.
pub fn parse(clients: &Value, monitors: &Value) -> Vec<ListedWindow> {
    let shown: Vec<i64> = monitors
        .as_array()
        .into_iter()
        .flatten()
        .flat_map(|m| {
            [&m["activeWorkspace"]["id"], &m["specialWorkspace"]["id"]]
                .into_iter()
                .filter_map(Value::as_i64)
                .filter(|id| *id != 0)
        })
        .collect();
    let mut list: Vec<(u8, i64, ListedWindow)> = clients
        .as_array()
        .into_iter()
        .flatten()
        .filter(|c| truthy(&c["mapped"]) && !truthy(&c["hidden"]))
        .filter(|c| {
            truthy(&c["pinned"])
                || c["workspace"]["id"]
                    .as_i64()
                    .is_some_and(|id| shown.contains(&id))
        })
        .filter_map(|c| {
            let at = c["at"].as_array()?;
            let size = c["size"].as_array()?;
            let n = |a: &Vec<Value>, i: usize| a.get(i)?.as_i64();
            let rect = PxRect::new(
                n(at, 0)? as i32,
                n(at, 1)? as i32,
                n(size, 0)?.max(0) as u32,
                n(size, 1)?.max(0) as u32,
            );
            let layer = if truthy(&c["fullscreen"]) {
                0
            } else if truthy(&c["floating"]) || truthy(&c["pinned"]) {
                1
            } else {
                2
            };
            let focus = c["focusHistoryID"].as_i64().unwrap_or(i64::MAX);
            let title = c["title"].as_str().unwrap_or_default().to_owned();
            Some((layer, focus, ListedWindow { title, rect }))
        })
        .collect();
    list.sort_by_key(|(layer, focus, _)| (*layer, *focus));
    list.into_iter().map(|(.., w)| w).collect()
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    fn client(title: &str, ws: i64, floating: bool, focus: i64) -> Value {
        json!({
            "address": "0x1", "mapped": true, "hidden": false,
            "at": [10, 40], "size": [800, 600],
            "workspace": {"id": ws, "name": ws.to_string()},
            "floating": floating, "pinned": false, "fullscreen": 0,
            "title": title, "focusHistoryID": focus
        })
    }

    #[test]
    fn clients_on_shown_workspaces_topmost_first() {
        let monitors = json!([
            {"id": 0, "activeWorkspace": {"id": 1}, "specialWorkspace": {"id": 0}},
            {"id": 1, "activeWorkspace": {"id": 3}, "specialWorkspace": {"id": -98}}
        ]);
        let mut hidden = client("minimised", 1, false, 5);
        hidden["hidden"] = json!(true);
        let mut full = client("game", 3, false, 4);
        full["fullscreen"] = json!(true);
        let mut pinned = client("pinned", 2, true, 6);
        pinned["pinned"] = json!(true);
        let clients = json!([
            client("tiled old", 1, false, 3),
            client("tiled new", 1, false, 0),
            client("floating", 1, true, 2),
            client("other workspace", 2, false, 1),
            client("scratchpad", -98, true, 7),
            hidden,
            full,
            pinned
        ]);
        let titles: Vec<_> = parse(&clients, &monitors)
            .into_iter()
            .map(|w| w.title)
            .collect();
        assert_eq!(
            titles,
            [
                "game",
                "floating",
                "pinned",
                "scratchpad",
                "tiled new",
                "tiled old"
            ]
        );
    }

    #[test]
    fn geometry_comes_from_at_and_size() {
        let monitors = json!([{"activeWorkspace": {"id": 1}}]);
        let w = parse(&json!([client("a", 1, false, 0)]), &monitors);
        assert_eq!(w[0].rect, PxRect::new(10, 40, 800, 600));
    }
}
