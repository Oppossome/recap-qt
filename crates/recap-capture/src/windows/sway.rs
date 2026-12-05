//! Sway: the IPC socket (`$SWAYSOCK`), `GET_TREE`. Spoken directly rather than by running
//! `swaymsg`, because the list is read on every freeze.

use std::io::{Read, Write};
use std::os::unix::net::UnixStream;
use std::path::PathBuf;
use std::time::Instant;

use recap_core::PxRect;
use serde_json::Value;

use super::{ListedWindow, WindowSource, remaining};
use crate::CaptureError;

const MAGIC: &[u8; 6] = b"i3-ipc";
const GET_TREE: u32 = 4;

pub struct SwaySource {
    socket: PathBuf,
}

impl SwaySource {
    pub fn from_env() -> Option<Self> {
        Some(Self {
            socket: std::env::var_os("SWAYSOCK")?.into(),
        })
    }
}

impl WindowSource for SwaySource {
    fn name(&self) -> &'static str {
        "sway"
    }

    fn windows(&self, deadline: Instant) -> Result<Vec<ListedWindow>, CaptureError> {
        let tree = request(&self.socket, GET_TREE, deadline)?;
        let tree: Value =
            serde_json::from_slice(&tree).map_err(|e| CaptureError::Windows(e.to_string()))?;
        Ok(parse_tree(&tree))
    }
}

/// One IPC round trip: `i3-ipc`, payload length and type (native endian), payload.
fn request(socket: &PathBuf, kind: u32, deadline: Instant) -> Result<Vec<u8>, CaptureError> {
    let io = |e: std::io::Error| CaptureError::Windows(format!("sway IPC: {e}"));
    let mut s = UnixStream::connect(socket).map_err(io)?;
    s.set_write_timeout(Some(remaining(deadline)?))
        .map_err(io)?;
    let mut msg = Vec::with_capacity(14);
    msg.extend_from_slice(MAGIC);
    msg.extend_from_slice(&0u32.to_ne_bytes());
    msg.extend_from_slice(&kind.to_ne_bytes());
    s.write_all(&msg).map_err(io)?;

    s.set_read_timeout(Some(remaining(deadline)?)).map_err(io)?;
    let mut header = [0u8; 14];
    s.read_exact(&mut header).map_err(io)?;
    if &header[..6] != MAGIC {
        return Err(CaptureError::Windows("sway IPC: bad reply".into()));
    }
    let len = u32::from_ne_bytes(header[6..10].try_into().unwrap()) as usize;
    let mut body = vec![0u8; len];
    s.read_exact(&mut body).map_err(io)?;
    Ok(body)
}

fn rect(v: &Value) -> Option<PxRect> {
    let n = |k| v.get(k)?.as_i64();
    Some(PxRect::new(
        n("x")? as i32,
        n("y")? as i32,
        n("width")?.max(0) as u32,
        n("height")?.max(0) as u32,
    ))
}

/// The visible windows of a `GET_TREE` reply, topmost first: fullscreen, then floating
/// (each workspace's `floating_nodes` is bottom to top), then tiled.
pub fn parse_tree(tree: &Value) -> Vec<ListedWindow> {
    let mut fullscreen = Vec::new();
    let mut floating = Vec::new();
    let mut tiled = Vec::new();
    walk(tree, false, &mut |node, is_floating| {
        let Some(w) = view(node) else { return };
        if node["fullscreen_mode"].as_i64().unwrap_or(0) != 0 {
            fullscreen.push(w);
        } else if is_floating {
            floating.push(w);
        } else {
            tiled.push(w);
        }
    });
    floating.reverse();
    fullscreen
        .into_iter()
        .chain(floating)
        .chain(tiled)
        .collect()
}

fn walk(node: &Value, floating: bool, f: &mut dyn FnMut(&Value, bool)) {
    f(node, floating);
    for child in node["nodes"].as_array().into_iter().flatten() {
        walk(child, floating, f);
    }
    for child in node["floating_nodes"].as_array().into_iter().flatten() {
        walk(child, true, f);
    }
}

/// A leaf container showing a window right now, with its title bar included.
fn view(node: &Value) -> Option<ListedWindow> {
    let kind = node["type"].as_str()?;
    if kind != "con" && kind != "floating_con" {
        return None;
    }
    let empty = |k: &str| node[k].as_array().is_none_or(|a| a.is_empty());
    if !empty("nodes") || !empty("floating_nodes") || node["visible"] != Value::Bool(true) {
        return None;
    }
    let mut r = rect(&node["rect"])?;
    // `rect` leaves the title bar out; it sits right above.
    if let Some(deco) = rect(&node["deco_rect"])
        && deco.width > 0
        && deco.height > 0
    {
        r = PxRect::new(
            r.x,
            r.y - deco.height as i32,
            r.width,
            r.height + deco.height,
        );
    }
    Some(ListedWindow {
        title: node["name"].as_str().unwrap_or_default().to_owned(),
        rect: r,
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    fn con(name: &str, x: i32, y: i32, w: u32, h: u32, visible: bool) -> Value {
        json!({
            "type": "con", "name": name, "visible": visible, "fullscreen_mode": 0,
            "rect": {"x": x, "y": y, "width": w, "height": h},
            "deco_rect": {"x": 0, "y": 0, "width": w, "height": 20},
            "nodes": [], "floating_nodes": []
        })
    }

    #[test]
    fn tree_gives_visible_views_topmost_first() {
        let mut float_low = con("float low", 300, 300, 200, 100, true);
        float_low["type"] = json!("floating_con");
        let mut float_top = con("float top", 350, 320, 200, 100, true);
        float_top["type"] = json!("floating_con");
        let tree = json!({
            "type": "root", "nodes": [{
                "type": "output", "name": "DP-1", "nodes": [{
                    "type": "workspace", "name": "1",
                    "nodes": [
                        con("editor", 0, 20, 960, 1060, true),
                        {"type": "con", "name": null, "nodes": [
                            con("tab shown", 960, 40, 960, 1040, true),
                            con("tab hidden", 960, 40, 960, 1040, false)
                        ], "floating_nodes": [], "rect": {"x": 960, "y": 0, "width": 960, "height": 1080}}
                    ],
                    "floating_nodes": [float_low, float_top]
                }, {
                    "type": "workspace", "name": "2",
                    "nodes": [con("other workspace", 0, 20, 1920, 1060, false)],
                    "floating_nodes": []
                }]
            }],
            "floating_nodes": []
        });
        let titles: Vec<_> = parse_tree(&tree).into_iter().map(|w| w.title).collect();
        assert_eq!(titles, ["float top", "float low", "editor", "tab shown"]);
    }

    #[test]
    fn title_bar_is_included_and_fullscreen_comes_first() {
        let mut full = con("video", 0, 0, 1920, 1080, true);
        full["fullscreen_mode"] = json!(1);
        full["deco_rect"] = json!({"x": 0, "y": 0, "width": 0, "height": 0});
        let tree = json!({"type": "workspace", "nodes": [con("term", 10, 30, 400, 300, true), full], "floating_nodes": []});
        let w = parse_tree(&tree);
        assert_eq!(w[0].title, "video");
        assert_eq!(w[0].rect, PxRect::new(0, 0, 1920, 1080));
        assert_eq!(w[1].rect, PxRect::new(10, 10, 400, 320));
    }
}
