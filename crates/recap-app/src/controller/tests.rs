use super::*;
use recap_annotate::Rgba;
use recap_core::{FrozenScreen, Output, PxSize, Scale};

pub(crate) fn desktop() -> FrozenDesktop {
    let screen = |name: &str, x: i32| FrozenScreen {
        output: Output {
            name: name.into(),
            geometry: PxRect::new(x, 0, 100, 80),
            scale: Scale(1.0),
        },
        frame: Frame::filled(PxSize::new(100, 80), [1, 2, 3, 255]),
    };
    FrozenDesktop {
        screens: vec![screen("A", 0), screen("B", 100)],
    }
}

pub(crate) fn in_screenshot() -> AppController {
    let mut c = AppController::default();
    assert!(c.begin_freeze());
    c.frozen(desktop(), &[], 1);
    assert!(c.choose_mode(Mode::Screenshot));
    c
}

#[test]
fn freeze_then_menu_then_cancel() {
    let mut c = AppController::default();
    assert!(c.begin_freeze());
    assert!(!c.begin_freeze(), "one overlay at a time");
    c.frozen(desktop(), &[], 1);
    assert_eq!(c.state(), OverlayState::Menu);
    assert_eq!(c.menu_screen(), 1);
    assert_eq!(c.escape(), EscapeOutcome::Cancelled);
    assert_eq!(c.state(), OverlayState::Idle);
    assert!(c.desktop().is_none());
}

#[test]
fn menu_follows_pointer_only_while_open() {
    let mut c = AppController::default();
    c.begin_freeze();
    c.frozen(desktop(), &[], 0);
    c.pointer_entered(1);
    assert_eq!(c.menu_screen(), 1);
    c.choose_mode(Mode::Screenshot);
    c.pointer_entered(0);
    assert_eq!(c.menu_screen(), 1);
    assert_eq!(c.focus_screen(), 0, "focus follows the pointer in the tool");
}

#[test]
fn escape_order_in_capture_tool() {
    let mut c = in_screenshot();
    c.select_full(0);
    assert_eq!(c.active_screen(), Some(0));
    assert_eq!(c.escape(), EscapeOutcome::ReselectRegion);
    assert_eq!(c.active_screen(), None);
    assert_eq!(c.escape(), EscapeOutcome::BackToMenu);
    assert_eq!(c.state(), OverlayState::Menu);
    assert_eq!(c.escape(), EscapeOutcome::Cancelled);
}

#[test]
fn selection_crops_frozen_frame() {
    let mut c = in_screenshot();
    assert!(c.selected_frame().is_none());
    c.pointer_pressed(1, PxPoint::new(10, 10));
    c.pointer_moved(1, PxPoint::new(40, 30), false);
    assert!(c.selected_frame().is_none(), "not while dragging");
    c.pointer_released(1, PxPoint::new(40, 30));
    let f = c.selected_frame().unwrap();
    assert_eq!(f.size(), PxSize::new(30, 20));
}

#[test]
fn one_screen_at_a_time() {
    let mut c = in_screenshot();
    c.select_full(0);
    c.pointer_pressed(1, PxPoint::new(10, 10));
    c.pointer_released(1, PxPoint::new(50, 50));
    assert_eq!(c.active_screen(), Some(0));
    assert_eq!(c.select(1).unwrap().phase(), Phase::Select);
}

#[test]
fn windows_become_screen_local() {
    let mut c = AppController::default();
    c.begin_freeze();
    let w = WindowInfo {
        title: "Editor".into(),
        rect: PxRect::new(110, 10, 50, 40),
    };
    c.frozen(desktop(), &[w], 0);
    c.choose_mode(Mode::Screenshot);
    c.pointer_moved(1, PxPoint::new(20, 20), false);
    let hovered = c.select(1).unwrap().hovered_window().unwrap();
    assert_eq!(hovered.rect, PxRect::new(10, 10, 50, 40));
    assert!(c.select(0).unwrap().hovered_window().is_none());
}

fn editing() -> AppController {
    let mut c = in_screenshot();
    c.pointer_pressed(0, PxPoint::new(10, 10));
    c.pointer_moved(0, PxPoint::new(90, 70), false);
    c.pointer_released(0, PxPoint::new(90, 70));
    c
}

fn drag(c: &mut AppController, a: (i32, i32), b: (i32, i32)) {
    c.pointer_pressed(0, PxPoint::new(a.0, a.1));
    c.pointer_moved(0, PxPoint::new(b.0, b.1), false);
    c.pointer_released(0, PxPoint::new(b.0, b.1));
}

#[test]
fn choosing_a_region_starts_annotating_with_the_style() {
    let mut c = in_screenshot();
    c.set_style(Style {
        tool: Tool::Rect,
        ..Style::default()
    });
    assert!(c.annotator().is_none());
    c.select_full(0);
    let a = c.annotator().unwrap();
    assert_eq!(a.tool(), Tool::Rect);
    assert_eq!(a.base().unwrap().size(), PxSize::new(100, 80));
}

#[test]
fn drags_inside_the_region_draw() {
    let mut c = editing();
    drag(&mut c, (20, 20), (60, 50));
    assert_eq!(c.annotator().unwrap().shapes().len(), 1);
    assert_eq!(
        c.select(0).unwrap().selection(),
        Some(PxRect::new(10, 10, 80, 60)),
        "the region did not move"
    );
}

#[test]
fn presses_outside_the_region_do_nothing() {
    let mut c = editing();
    drag(&mut c, (2, 2), (5, 75));
    assert!(c.annotator().unwrap().shapes().is_empty());
}

#[test]
fn select_tool_on_empty_space_moves_the_region() {
    let mut c = editing();
    drag(&mut c, (20, 20), (60, 50));
    c.annotate(|a| a.set_tool(Tool::Select));
    drag(&mut c, (80, 20), (85, 25));
    assert_eq!(
        c.select(0).unwrap().selection(),
        Some(PxRect::new(15, 15, 80, 60))
    );
    // Over the arrow: the arrow moves instead.
    drag(&mut c, (40, 35), (45, 35));
    assert_eq!(
        c.select(0).unwrap().selection(),
        Some(PxRect::new(15, 15, 80, 60))
    );
    let start = c.annotator().unwrap().shapes()[0].points[0];
    assert_eq!(start, Pt::new(25.0, 20.0));
}

#[test]
fn handles_still_resize_while_annotating() {
    let mut c = editing();
    drag(&mut c, (90, 70), (95, 75));
    assert_eq!(
        c.select(0).unwrap().selection(),
        Some(PxRect::new(10, 10, 85, 65))
    );
    assert!(c.annotator().unwrap().shapes().is_empty());
}

#[test]
fn escape_deselects_before_reselecting() {
    let mut c = editing();
    drag(&mut c, (20, 20), (60, 50));
    c.annotate(|a| a.set_tool(Tool::Select));
    c.pointer_pressed(0, PxPoint::new(40, 35));
    c.pointer_released(0, PxPoint::new(40, 35));
    assert!(c.annotator().unwrap().selected().is_some());
    assert_eq!(c.escape(), EscapeOutcome::Annotation);
    assert!(c.annotator().unwrap().selected().is_none());
    assert_eq!(c.escape(), EscapeOutcome::ReselectRegion);
    assert!(c.annotator().is_none());
    assert_eq!(
        c.style().tool,
        Tool::Select,
        "style carries to the next region"
    );
}

#[test]
fn escape_cancels_typing_first() {
    let mut c = editing();
    c.annotate(|a| a.set_tool(Tool::Text));
    c.pointer_pressed(0, PxPoint::new(30, 30));
    c.pointer_released(0, PxPoint::new(30, 30));
    assert!(c.annotator().unwrap().text_draft().is_some());
    assert_eq!(c.escape(), EscapeOutcome::Annotation);
    assert!(c.annotator().unwrap().text_draft().is_none());
    assert!(c.annotator().unwrap().shapes().is_empty());
}

#[test]
fn flatten_commits_text_and_clips_to_region() {
    let mut c = editing();
    c.annotate(|a| a.set_tool(Tool::Text));
    c.pointer_pressed(0, PxPoint::new(30, 30));
    c.annotate(|a| a.set_text("hi"));
    let (frame, sel, ops) = c.flatten().unwrap();
    assert_eq!(frame.size(), PxSize::new(80, 60));
    assert_eq!(sel, PxRect::new(10, 10, 80, 60));
    assert_eq!(c.annotator().unwrap().shapes().len(), 1);
    assert!(ops.ops.iter().any(|o| matches!(
        o,
        recap_annotate::Op::Clip(r) if *r == RectF::new(10.0, 10.0, 80.0, 60.0)
    )));
}

#[test]
fn canvas_draws_only_on_the_active_screen() {
    let mut c = editing();
    drag(&mut c, (20, 20), (60, 50));
    assert!(!c.annotation_scene(0).is_empty());
    assert!(c.annotation_scene(1).is_empty());
}

#[test]
fn cursor_follows_tool_and_place() {
    let mut c = editing();
    c.pointer_moved(0, PxPoint::new(50, 40), false);
    assert_eq!(c.cursor(0), CursorHint::Crosshair, "arrow tool inside");
    c.pointer_moved(0, PxPoint::new(30, 2), false);
    assert_eq!(c.cursor(0), CursorHint::Arrow, "outside the region");
    c.pointer_moved(0, PxPoint::new(90, 70), false);
    assert_eq!(c.cursor(0), CursorHint::ResizeDiagonalDown);
    c.annotate(|a| a.set_tool(Tool::Text));
    c.pointer_moved(0, PxPoint::new(50, 40), false);
    assert_eq!(c.cursor(0), CursorHint::Text);
    c.annotate(|a| a.set_tool(Tool::Select));
    assert_eq!(c.cursor(0), CursorHint::Grab);
}

#[test]
fn shape_handles_win_over_region_handles() {
    let mut c = editing();
    // An arrow ending right by the region's south-east handle (90, 70).
    drag(&mut c, (20, 20), (88, 68));
    c.annotate(|a| a.set_tool(Tool::Select));
    drag(&mut c, (50, 45), (50, 45));
    assert!(c.annotator().unwrap().selected().is_some());
    c.pointer_moved(0, PxPoint::new(88, 68), false);
    assert_eq!(c.cursor(0), CursorHint::Crosshair, "the arrow's end handle");
    drag(&mut c, (88, 68), (60, 30));
    let shape = &c.annotator().unwrap().shapes()[0];
    assert_eq!(shape.points[1], Pt::new(60.0, 30.0));
    assert_eq!(
        c.select(0).unwrap().selection(),
        Some(PxRect::new(10, 10, 80, 60)),
        "the region is unchanged"
    );
}

#[test]
fn revision_moves_with_changes() {
    let mut c = editing();
    let r0 = c.annotation_rev();
    c.pointer_moved(0, PxPoint::new(50, 40), false);
    assert_eq!(c.annotation_rev(), r0, "hovering redraws nothing");
    drag(&mut c, (20, 20), (60, 50));
    assert_ne!(c.annotation_rev(), r0);
}

#[test]
fn captures_go_to_quick_access_on_their_screen() {
    let mut c = editing();
    let frame = c.selected_frame().unwrap();
    let capture = Capture::Image {
        path: None,
        frame: Arc::new(frame),
    };
    c.close();
    let (id, pushed_out) = c.add_capture(capture, "Shot.png".into(), "/tmp/Shot.png".into(), 1);
    assert!(pushed_out.is_empty());
    assert_eq!(c.quick_screen(), 1);
    assert_eq!(c.quick().get(id).unwrap().name, "Shot.png");
    let t = crate::captures::Toast::ok("Copied", "check");
    c.push_quick_toast(t.clone());
    assert_eq!(c.take_quick_toast(), Some(t));
    assert_eq!(c.take_quick_toast(), None);
}

#[test]
fn quick_access_survives_the_overlay() {
    let mut c = editing();
    let capture = Capture::Image {
        path: None,
        frame: Arc::new(c.selected_frame().unwrap()),
    };
    c.add_capture(capture, "A.png".into(), "/tmp/A.png".into(), 0);
    c.close();
    assert_eq!(c.quick().len(), 1);
}

pub(crate) fn in_mode(mode: Mode) -> AppController {
    let mut c = AppController::default();
    c.begin_freeze();
    c.frozen(desktop(), &[], 0);
    assert!(c.choose_mode(mode));
    c
}

#[test]
fn grab_text_reads_a_dragged_region() {
    let mut c = in_mode(Mode::Ocr);
    assert_eq!(c.state(), OverlayState::Ocr);
    c.ocr_press(1, PxPoint::new(10, 10));
    c.ocr_motion(1, PxPoint::new(60, 40));
    assert!(c.ocr().unwrap().is_dragging());
    let (job, frame, rect) = c.ocr_release(1, PxPoint::new(60, 40)).unwrap();
    assert_eq!(rect, PxRect::new(10, 10, 50, 30));
    assert_eq!(frame.size(), PxSize::new(100, 80));
    assert!(c.ocr().unwrap().busy);
    assert!(c.ocr_finished(job, OcrResult::default()));
    assert!(!c.ocr().unwrap().busy && c.ocr().unwrap().result.is_some());
    assert_eq!(c.focus_screen(), 1, "focus stays with the region");
}

#[test]
fn tiny_regions_and_stale_results_are_dropped() {
    let mut c = in_mode(Mode::Ocr);
    c.ocr_press(0, PxPoint::new(10, 10));
    assert!(
        c.ocr_release(0, PxPoint::new(15, 40)).is_none(),
        "5 px wide"
    );
    assert!(c.ocr().unwrap().rect.is_none());
    c.ocr_press(0, PxPoint::new(10, 10));
    let (old, ..) = c.ocr_release(0, PxPoint::new(50, 50)).unwrap();
    c.ocr_new_area();
    assert!(
        !c.ocr_finished(old, OcrResult::default()),
        "that region is gone"
    );
    assert!(c.ocr().unwrap().result.is_none());
}

#[test]
fn results_from_an_earlier_grab_text_session_are_dropped() {
    let mut c = in_mode(Mode::Ocr);
    c.ocr_press(0, PxPoint::new(10, 10));
    let (old, ..) = c.ocr_release(0, PxPoint::new(50, 50)).unwrap();
    assert_eq!(c.escape(), EscapeOutcome::BackToMenu);
    assert!(c.ocr().is_none(), "the session went with the mode");
    assert!(c.choose_mode(Mode::Ocr));
    assert!(!c.ocr_finished(old, OcrResult::default()));
    assert!(c.ocr().unwrap().result.is_none());
}

#[test]
fn late_recorder_results_after_close_change_nothing() {
    let mut c = recording();
    c.close();
    assert!(c.record_mut().is_none());
    // What a recorder completion does when it arrives after the overlay closed.
    if let Some(r) = c.record_mut() {
        r.phase = RecPhase::Live;
    }
    assert_eq!(c.state(), OverlayState::Idle);
    assert!(c.begin_freeze());
    c.frozen(desktop(), &[], 0);
    assert!(c.choose_mode(Mode::Record));
    assert_eq!(c.record().unwrap().phase, RecPhase::Starting);
}

#[test]
fn leaving_a_screenshot_keeps_its_style() {
    let mut c = in_screenshot();
    c.select_full(0);
    let green = Rgba::parse_hex("#3ddc97").unwrap();
    c.annotate(|a| a.set_colour(green));
    assert_eq!(c.escape(), EscapeOutcome::ReselectRegion);
    assert!(c.annotator().is_none());
    assert_eq!(c.style().colour, green);
    assert_eq!(c.escape(), EscapeOutcome::BackToMenu);
    assert!(c.choose_mode(Mode::Screenshot));
    c.select_full(1);
    assert_eq!(c.annotator().unwrap().style().colour, green);
}

#[test]
fn regions_stay_on_the_screen() {
    let mut c = in_mode(Mode::Ocr);
    c.ocr_press(0, PxPoint::new(50, 50));
    let (_, _, rect) = c.ocr_release(0, PxPoint::new(500, -20)).unwrap();
    assert_eq!(rect, PxRect::new(50, 0, 50, 50));
}

#[test]
fn escape_from_either_mode_returns_to_the_menu() {
    for mode in [Mode::Ocr, Mode::Colour] {
        let mut c = in_mode(mode);
        assert_eq!(c.escape(), EscapeOutcome::BackToMenu);
        assert_eq!(c.state(), OverlayState::Menu);
    }
}

#[test]
fn colour_reads_frozen_pixels() {
    let c = in_mode(Mode::Colour);
    assert_eq!(c.pixel(0, PxPoint::new(5, 5)), Some([1, 2, 3, 255]));
    assert_eq!(c.pixel(0, PxPoint::new(500, 5)), None);
}

pub(crate) fn recording() -> AppController {
    let mut c = in_mode(Mode::Record);
    assert_eq!(c.record().unwrap().phase, RecPhase::Starting);
    c.record_cast_ready(&[Some(PxSize::new(100, 80)), None]);
    assert_eq!(c.record().unwrap().phase, RecPhase::Select);
    c
}

#[test]
fn recording_esc_order() {
    let mut c = recording();
    assert!(c.record_mut().unwrap().select_full(0));
    assert_eq!(c.record().unwrap().phase, RecPhase::Countdown);
    assert_eq!(
        c.escape(),
        EscapeOutcome::ReselectRegion,
        "Esc in the countdown"
    );
    assert_eq!(c.record().unwrap().phase, RecPhase::Select);
    c.record_mut().unwrap().select_full(0);
    c.record_mut().unwrap().phase = RecPhase::Live;
    assert_eq!(c.escape(), EscapeOutcome::Discard, "Esc while recording");
    assert_eq!(c.record().unwrap().phase, RecPhase::Select);
    assert_eq!(c.escape(), EscapeOutcome::Cancelled);
    assert_eq!(c.state(), OverlayState::Idle);
}

#[test]
fn recording_only_on_shared_screens() {
    let mut c = recording();
    assert!(!c.record_mut().unwrap().select_full(1));
    assert!(c.record().unwrap().live().is_shared(0) && !c.record().unwrap().live().is_shared(1));
    c.record_mut().unwrap().select_full(0);
    assert_eq!(c.focus_screen(), 0);
}

#[test]
fn refused_screencast_returns_to_the_menu() {
    let mut c = in_mode(Mode::Record);
    c.record_failed();
    assert_eq!(c.state(), OverlayState::Menu);
    assert!(c.desktop().is_some(), "still frozen");
}

#[test]
fn saving_ignores_escape() {
    let mut c = recording();
    c.record_mut().unwrap().select_full(0);
    c.record_mut().unwrap().phase = RecPhase::Saving;
    assert_eq!(c.escape(), EscapeOutcome::Ignored);
}

fn scrolling() -> AppController {
    let mut c = in_mode(Mode::Scroll);
    assert_eq!(c.scroll().unwrap().phase, ScrollPhase::Starting);
    c.scroll_cast_ready(&[Some(PxSize::new(100, 80)), None], true);
    assert_eq!(c.scroll().unwrap().phase, ScrollPhase::Select);
    c
}

#[test]
fn scrolling_capture_esc_order() {
    let mut c = scrolling();
    let s = c.scroll_mut().unwrap();
    s.press(0, PxPoint::new(10, 10));
    s.motion(0, PxPoint::new(90, 70));
    s.release(0, PxPoint::new(90, 70));
    assert_eq!(c.scroll().unwrap().phase, ScrollPhase::Capturing);
    assert_eq!(c.live().unwrap().1, Some((0, PxRect::new(10, 10, 80, 60))));
    assert_eq!(c.focus_screen(), 0);
    assert_eq!(
        c.escape(),
        EscapeOutcome::ReselectRegion,
        "Esc while capturing"
    );
    assert_eq!(c.scroll().unwrap().phase, ScrollPhase::Select);
    assert_eq!(c.escape(), EscapeOutcome::Refreeze, "Esc while choosing");
    assert_eq!(c.state(), OverlayState::Idle);
    assert!(c.desktop().is_none(), "frozen again from scratch");
}

#[test]
fn scrolling_capture_carries_the_capture_tool_region() {
    let mut c = in_mode(Mode::Screenshot);
    assert!(!c.scroll_from_tool(), "no region yet");
    drag(&mut c, (20, 10), (80, 60));
    assert!(c.scroll_from_tool());
    assert_eq!(c.state(), OverlayState::Scroll);
    // The cast has twice the resolution of the frozen screen.
    c.scroll_cast_ready(&[Some(PxSize::new(200, 160)), None], false);
    let s = c.scroll().unwrap();
    assert_eq!(s.phase, ScrollPhase::Capturing);
    assert_eq!(s.region, Some((0, PxRect::new(40, 20, 120, 100))));
    assert!(!s.can_auto);
    assert_eq!(c.live_scale(0), 2.0);
}

#[test]
fn refused_scrolling_capture_returns_to_the_menu() {
    let mut c = in_mode(Mode::Scroll);
    assert_eq!(
        c.escape(),
        EscapeOutcome::Cancelled,
        "Esc while the portal asks"
    );
    let mut c = in_mode(Mode::Scroll);
    c.scroll_failed();
    assert_eq!(c.state(), OverlayState::Menu);
    assert!(c.desktop().is_some(), "still frozen");
}
