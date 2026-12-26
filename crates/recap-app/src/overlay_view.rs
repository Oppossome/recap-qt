//! What the overlay windows show, worked out from the [`AppController`]: the selection,
//! hover, cursor, annotation state and Grab text results, in logical pixels of each screen.
//!
//! Pure and Qt-free, so it is tested here; the `Overlay` bridge only copies a view into its
//! properties (architecture §07: QML works in logical pixels, the controller in device ones).

use recap_annotate::Style;
use recap_core::selection::{CursorHint, Phase};
use recap_core::{Pt, PxRect, RectF};

use crate::controller::{AppController, OcrSelect, OverlayState};

/// `r` in logical pixels of a screen with `scale`.
pub fn to_logical(r: PxRect, scale: f64) -> RectF {
    RectF::new(
        r.x as f64 / scale,
        r.y as f64 / scale,
        r.width as f64 / scale,
        r.height as f64 / scale,
    )
}

/// The capture tool and the live-screen modes (see [`overlay_view`]).
#[derive(Debug, Clone, PartialEq)]
pub struct OverlayView {
    pub state: &'static str,
    pub generation: i32,
    pub menu_screen: i32,
    pub focus_screen: i32,
    /// -1: none.
    pub pointer_screen: i32,
    /// The screen with the selection, or -1.
    pub active_screen: i32,
    /// `select` or `edit`.
    pub phase: &'static str,
    pub selection: RectF,
    /// `W × H` of the selection in device pixels.
    pub size_label: String,
    /// The window under the pointer while choosing (empty otherwise).
    pub hover_rect: RectF,
    /// `Title · W × H`, empty when no window is hovered.
    pub hover_label: String,
    pub dragging: bool,
    /// Only the capture tool sets a cursor; `None` leaves the default arrow.
    pub cursor: Option<CursorHint>,
    pub can_snap: bool,
    pub annotation_rev: i32,
    pub style: Style,
    pub can_undo: bool,
    pub can_redo: bool,
    pub shape_selected: bool,
    pub text: Option<TextView>,
}

/// The text being typed: where, how large and in which colour (logical px).
#[derive(Debug, Clone, PartialEq)]
pub struct TextView {
    pub at: Pt,
    pub font_px: f64,
    pub colour: String,
}

pub fn overlay_view(c: &AppController) -> OverlayView {
    let annotator = c.annotator();
    let text = annotator.and_then(|a| {
        let t = a.text_draft()?;
        let scale = c.scale(c.active_screen()?);
        Some(TextView {
            at: Pt::new(t.at.x / scale, t.at.y / scale),
            font_px: t.font_px() / scale,
            colour: t.colour.to_hex(),
        })
    });
    // On the live screens (recording, scrolling capture), the area and hover come from that
    // session.
    let live = c.live();
    let sel = |i: usize| match live {
        Some((l, _)) => l.select(i),
        None => c.select(i),
    };
    let scale = |i: usize| c.live_scale(i);
    let active = match live {
        Some(_) => c.live_active_screen(),
        None => c.active_screen(),
    };
    let pointer = c.pointer_screen();
    let (phase, selection, size_label, dragging) = active
        .and_then(|i| Some((i, sel(i)?)))
        .and_then(|(i, s)| {
            // A chosen area on the live screens is the region, not the drag.
            let r = match live {
                Some((_, region)) => region.map(|(_, r)| r).or(s.selection())?,
                None => s.selection()?,
            };
            let phase = if s.phase() == Phase::Edit {
                "edit"
            } else {
                "select"
            };
            Some((
                phase,
                to_logical(r, scale(i)),
                r.size().label(),
                s.is_dragging(),
            ))
        })
        .unwrap_or(("select", RectF::default(), String::new(), false));
    let (hover_rect, hover_label, cursor) = pointer
        .and_then(|i| Some((i, sel(i)?)))
        .map(|(i, s)| {
            let cursor = (c.state() == OverlayState::Screenshot).then(|| c.cursor(i));
            match s.hovered_window() {
                Some(w) if active.is_none() => (
                    to_logical(w.rect, scale(i)),
                    format!("{}  ·  {}", w.title, w.rect.size().label()),
                    cursor,
                ),
                _ => (RectF::default(), String::new(), cursor),
            }
        })
        .unwrap_or((RectF::default(), String::new(), None));
    OverlayView {
        state: c.state().id(),
        generation: c.generation() as i32,
        menu_screen: c.menu_screen() as i32,
        focus_screen: c.focus_screen() as i32,
        pointer_screen: pointer.map_or(-1, |p| p as i32),
        active_screen: active.map_or(-1, |a| a as i32),
        phase,
        selection,
        size_label,
        hover_rect,
        hover_label,
        dragging,
        cursor,
        can_snap: c.can_snap(),
        annotation_rev: c.annotation_rev() as i32,
        style: c.style(),
        can_undo: annotator.is_some_and(|a| a.can_undo()),
        can_redo: annotator.is_some_and(|a| a.can_redo()),
        shape_selected: annotator.is_some_and(|a| a.selected().is_some()),
        text,
    }
}

/// Grab text: the region being read and what was found (see [`ocr_view`]).
#[derive(Debug, Clone, PartialEq)]
pub struct OcrView {
    pub screen: i32,
    pub rect: RectF,
    pub size_label: String,
    /// ``, `dragging`, `scanning` or `done`.
    pub state: &'static str,
    pub text: String,
    pub words: i32,
    pub lines: i32,
    pub language: String,
    /// One per line found, logical px.
    pub boxes: Vec<RectF>,
}

pub fn ocr_view(c: &AppController) -> OcrView {
    // Outside Grab text: nothing to show.
    let none = OcrSelect::default();
    let sel = c.ocr().unwrap_or(&none);
    let scale = c.scale(sel.screen);
    let result = sel.result.as_ref();
    OcrView {
        screen: sel.screen as i32,
        rect: sel.rect.map_or(RectF::default(), |r| to_logical(r, scale)),
        size_label: sel.rect.map(|r| r.size().label()).unwrap_or_default(),
        state: match (&sel.rect, sel.is_dragging(), sel.busy, result) {
            (None, ..) => "",
            (_, true, ..) => "dragging",
            (_, _, true, _) => "scanning",
            (_, _, _, Some(_)) => "done",
            _ => "",
        },
        text: result.map(|r| r.text.clone()).unwrap_or_default(),
        words: result.map_or(0, |r| r.words as i32),
        lines: result.map_or(0, |r| r.lines.len() as i32),
        language: result.map(|r| r.language.clone()).unwrap_or_default(),
        boxes: result.map_or(Vec::new(), |r| {
            r.lines.iter().map(|l| to_logical(l.rect, scale)).collect()
        }),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::command::Mode;
    use crate::controller::tests::{desktop, in_mode, in_screenshot, recording};
    use recap_capture::WindowInfo;
    use recap_core::{FrozenDesktop, PxPoint, PxSize, Scale};
    use recap_ocr::{OcrLine, OcrResult};

    /// [`desktop`] with screen B at 2× (device px twice the logical ones).
    fn hidpi() -> FrozenDesktop {
        let mut d = desktop();
        d.screens[1].output.scale = Scale(2.0);
        d
    }

    #[test]
    fn idle_shows_nothing() {
        let v = overlay_view(&AppController::default());
        assert_eq!(v.state, "idle");
        assert_eq!((v.pointer_screen, v.active_screen), (-1, -1));
        assert_eq!(v.phase, "select");
        assert_eq!(v.selection, RectF::default());
        assert!(v.size_label.is_empty() && v.hover_label.is_empty());
        assert_eq!(v.cursor, None);
        assert!(!v.can_undo && !v.can_redo && !v.shape_selected);
        assert_eq!(v.text, None);
    }

    #[test]
    fn selection_is_logical_and_labelled_in_device_px() {
        let mut c = AppController::default();
        c.begin_freeze();
        c.frozen(hidpi(), &[], 1);
        c.choose_mode(Mode::Screenshot);
        c.pointer_pressed(1, PxPoint::new(20, 10));
        c.pointer_moved(1, PxPoint::new(80, 50), false);
        let v = overlay_view(&c);
        assert_eq!(v.active_screen, 1);
        assert!(v.dragging);
        assert_eq!(v.phase, "select");
        c.pointer_released(1, PxPoint::new(80, 50));
        let v = overlay_view(&c);
        assert!(!v.dragging);
        assert_eq!(v.phase, "edit");
        assert_eq!(v.selection, RectF::new(10.0, 5.0, 30.0, 20.0));
        assert_eq!(v.size_label, PxSize::new(60, 40).label());
    }

    #[test]
    fn hovered_window_shows_only_while_choosing() {
        let mut c = AppController::default();
        c.begin_freeze();
        let w = WindowInfo {
            title: "Editor".into(),
            rect: PxRect::new(110, 10, 50, 40),
        };
        c.frozen(desktop(), &[w], 0);
        c.choose_mode(Mode::Screenshot);
        c.pointer_entered(1);
        c.pointer_moved(1, PxPoint::new(20, 20), false);
        let v = overlay_view(&c);
        assert_eq!(v.pointer_screen, 1);
        assert_eq!(v.hover_rect, RectF::new(10.0, 10.0, 50.0, 40.0));
        assert!(
            v.hover_label.starts_with("Editor  ·  "),
            "{}",
            v.hover_label
        );
        assert!(v.cursor.is_some(), "the capture tool sets a cursor");

        c.select_full(0);
        let v = overlay_view(&c);
        assert_eq!(
            v.hover_rect,
            RectF::default(),
            "not once a region is chosen"
        );
        assert!(v.hover_label.is_empty());
    }

    #[test]
    fn annotation_state_follows_the_annotator() {
        let mut c = in_screenshot();
        c.select_full(0);
        let v = overlay_view(&c);
        assert!(!v.can_undo);
        c.pointer_pressed(0, PxPoint::new(10, 10));
        c.pointer_moved(0, PxPoint::new(50, 40), false);
        c.pointer_released(0, PxPoint::new(50, 40));
        let after = overlay_view(&c);
        assert!(after.can_undo && !after.can_redo);
        assert_ne!(after.annotation_rev, v.annotation_rev);
        c.annotate(|a| a.undo());
        let v = overlay_view(&c);
        assert!(!v.can_undo && v.can_redo);
    }

    #[test]
    fn text_draft_is_placed_in_logical_px() {
        let mut c = AppController::default();
        c.begin_freeze();
        c.frozen(hidpi(), &[], 1);
        c.choose_mode(Mode::Screenshot);
        c.select_full(1);
        c.annotate(|a| a.set_tool(recap_annotate::Tool::Text));
        c.pointer_pressed(1, PxPoint::new(40, 20));
        c.pointer_released(1, PxPoint::new(40, 20));
        let t = overlay_view(&c).text.expect("typing");
        assert_eq!(t.at, Pt::new(20.0, 10.0));
        assert!(t.font_px > 0.0);
        assert!(t.colour.starts_with('#'));
    }

    #[test]
    fn only_the_capture_tool_sets_a_cursor() {
        let mut c = in_mode(Mode::Ocr);
        c.pointer_entered(0);
        c.pointer_moved(0, PxPoint::new(5, 5), false);
        assert_eq!(overlay_view(&c).cursor, None);
    }

    #[test]
    fn recording_area_comes_from_the_live_session() {
        let mut c = recording();
        assert_eq!(overlay_view(&c).active_screen, -1, "nothing chosen yet");
        assert!(c.record_mut().unwrap().select_full(0));
        let v = overlay_view(&c);
        assert_eq!(v.state, "record");
        assert_eq!(v.active_screen, 0);
        assert_eq!(v.selection, RectF::new(0.0, 0.0, 100.0, 80.0));
        assert_eq!(v.size_label, PxSize::new(100, 80).label());
    }

    #[test]
    fn grab_text_moves_from_dragging_to_done() {
        let mut c = in_mode(Mode::Ocr);
        assert_eq!(ocr_view(&c).state, "");
        c.ocr_press(1, PxPoint::new(10, 10));
        c.ocr_motion(1, PxPoint::new(60, 40));
        assert_eq!(ocr_view(&c).state, "dragging");
        let (job, ..) = c.ocr_release(1, PxPoint::new(60, 40)).unwrap();
        let v = ocr_view(&c);
        assert_eq!(v.state, "scanning");
        assert_eq!(v.screen, 1);
        assert_eq!(v.rect, RectF::new(10.0, 10.0, 50.0, 30.0));
        let result = OcrResult {
            lines: vec![OcrLine {
                rect: PxRect::new(12, 12, 40, 8),
                text: "Hello world".into(),
            }],
            text: "Hello world".into(),
            words: 2,
            language: "EN".into(),
        };
        c.ocr_finished(job, result);
        let v = ocr_view(&c);
        assert_eq!(v.state, "done");
        assert_eq!((v.words, v.lines), (2, 1));
        assert_eq!(v.text, "Hello world");
        assert_eq!(v.language, "EN");
        assert_eq!(v.boxes, vec![RectF::new(12.0, 12.0, 40.0, 8.0)]);
    }

    #[test]
    fn outside_grab_text_the_ocr_view_is_empty() {
        let v = ocr_view(&in_screenshot());
        assert_eq!(v.state, "");
        assert!(v.boxes.is_empty() && v.text.is_empty());
    }
}
