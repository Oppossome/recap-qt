//! The scrolling capture's own thread (architecture §04 › Scrolling capture): it takes the
//! newest frame of the region about 30 times a second, stitches it in, turns the wheel for
//! Auto-scroll and reports back a few times a second. No Qt here: the `Overlay` bridge
//! passes [`Update`]s on to the GUI thread.

use std::sync::Arc;
use std::sync::mpsc::{self, Receiver, RecvTimeoutError, Sender};
use std::thread::JoinHandle;
use std::time::{Duration, Instant};

use recap_capture::screencast::{AutoScroll, Screencast};
use recap_core::{Frame, PxPoint, PxRect, PxSize, VideoFrame};
use recap_stitch::{Push, Status, Stitcher};

use crate::scrolling::{AutoPace, Pace};

/// How often a frame is taken.
const FRAME_EVERY: Duration = Duration::from_millis(33);
/// How often the overlay hears about it (status and preview).
const REPORT_EVERY: Duration = Duration::from_millis(100);
/// The preview is drawn at most this big (device px); QML scales it down further.
const PREVIEW_MAX: PxSize = PxSize::new(360, 1600);
/// No movement for this long after the start: "Nothing scrolls there".
const STILL_FOR: Duration = Duration::from_secs(5);
/// No frame is taken for this long after the start, so the screen can settle first (the
/// selection overlay going away, the cast catching up). The first frame is the top of the
/// image.
const SETTLE: Duration = Duration::from_millis(250);

/// What to do with the image once it is put together.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Finish {
    Export { copy: bool, save: bool },
    Editor,
}

pub enum Cmd {
    /// Start over from the next frame.
    Restart,
    /// Auto-scroll on or off.
    Auto(bool),
    /// Put the image together and end; [`Update::Finished`] passes `Finish` back.
    Finish(Finish),
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Event {
    /// Auto-scroll reached the end of the page.
    AutoEnded,
    /// Auto-scroll stopped: the page was scrolled by hand, or the wheel could not be turned.
    AutoStopped,
    /// The image reached the size limit.
    Limit,
    /// The page has not moved since the capture began.
    NotMoving,
}

pub enum Update {
    Progress {
        status: Status,
        preview: Frame,
    },
    Event(Event),
    /// The image (`None`: no frame ever arrived) and how it ended.
    Finished(Finish, Option<(Frame, Status)>),
}

/// The running thread. Dropping it ends the thread without an image (it is not waited
/// for: it may be reading a frame).
pub struct ScrollWorker {
    cmds: Sender<Cmd>,
    _thread: JoinHandle<()>,
}

impl ScrollWorker {
    /// Stitch `cast`'s frames (its crop is the region: `rect` of `screen`), sending updates
    /// to `report`.
    pub fn start(
        cast: Arc<dyn Screencast>,
        screen: usize,
        rect: PxRect,
        report: impl Fn(Update) + Send + 'static,
    ) -> Self {
        let (cmds, rx) = mpsc::channel();
        let wheel = cast.auto_scroll();
        // The wheel turns over the middle of the region.
        let centre = PxPoint::new(
            rect.x + rect.width as i32 / 2,
            rect.y + rect.height as i32 / 2,
        );
        let thread = std::thread::Builder::new()
            .name("recap-stitch".into())
            .spawn(move || {
                run(
                    &move || cast.latest(),
                    wheel.map(|w| (w, screen, centre)),
                    rx,
                    &report,
                )
            })
            .expect("spawn the stitching thread");
        Self {
            cmds,
            _thread: thread,
        }
    }

    pub fn send(&self, cmd: Cmd) {
        let _ = self.cmds.send(cmd);
    }
}

type Wheel = (Arc<dyn AutoScroll>, usize, PxPoint);

fn run(
    latest: &dyn Fn() -> Option<Arc<VideoFrame>>,
    wheel: Option<Wheel>,
    cmds: Receiver<Cmd>,
    report: &dyn Fn(Update),
) {
    let mut st: Option<Stitcher> = None;
    let mut last: Option<Arc<VideoFrame>> = None;
    let mut pace = AutoPace::default();
    let mut restart = false;
    let mut reported = Instant::now() - REPORT_EVERY;
    // The status last reported: the preview is only drawn again when it changes.
    let mut last_status: Option<Status> = None;
    let began = Instant::now();
    let mut told_still = false;
    let mut told_limit = false;
    loop {
        match cmds.recv_timeout(FRAME_EVERY) {
            Ok(Cmd::Restart) => {
                restart = true;
                pace.set(false, None);
                told_limit = false;
                last_status = None;
            }
            Ok(Cmd::Auto(on)) => pace.set(on, st.as_ref().map(|s| s.status().position)),
            Ok(Cmd::Finish(then)) => {
                report(Update::Finished(then, st.map(|s| (s.finish(), s.status()))));
                return;
            }
            Err(RecvTimeoutError::Timeout) => {}
            Err(RecvTimeoutError::Disconnected) => return,
        }
        let now = Instant::now();
        if now - began < SETTLE {
            continue;
        }
        // Take the newest frame; the same one twice changes nothing.
        if let Some(frame) = latest()
            && !last.as_ref().is_some_and(|l| Arc::ptr_eq(l, &frame))
        {
            match &mut st {
                Some(s) if restart => s.restart(&frame),
                Some(s) => match s.push(&frame) {
                    Push::Limit if !told_limit => {
                        told_limit = true;
                        pace.set(false, None);
                        report(Update::Event(Event::Limit));
                    }
                    _ => {}
                },
                None => st = Some(Stitcher::new(&frame, recap_stitch::LIMIT)),
            }
            restart = false;
            last = Some(frame);
        }
        let Some(s) = &st else { continue };
        let status = s.status();
        if !told_still && !status.moved && now - began >= STILL_FOR {
            told_still = true;
            report(Update::Event(Event::NotMoving));
        }
        match pace.tick(Some(status.position), now) {
            Pace::Step => {
                let turned = wheel
                    .as_ref()
                    .map(|(w, screen, at)| w.scroll(*screen, *at, 1));
                if !matches!(turned, Some(Ok(()))) {
                    if let Some(Err(e)) = turned {
                        eprintln!("recap: auto-scroll: {e}");
                    }
                    pace.set(false, None);
                    report(Update::Event(Event::AutoStopped));
                }
            }
            Pace::Ended => report(Update::Event(Event::AutoEnded)),
            Pace::Interrupted => report(Update::Event(Event::AutoStopped)),
            Pace::Wait => {}
        }
        if last_status != Some(status) && now - reported >= REPORT_EVERY {
            reported = now;
            last_status = Some(status);
            report(Update::Progress {
                status,
                preview: s.preview(PREVIEW_MAX),
            });
        }
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Mutex;

    use recap_core::PixelFormat;

    use super::*;

    /// A tall page seen through a 40×60 window at `scroll`.
    fn view(scroll: usize) -> Arc<VideoFrame> {
        let (w, h) = (40usize, 60usize);
        let mut data = Vec::with_capacity(w * h * 4);
        for y in 0..h {
            let row = (y + scroll) as u32;
            for x in 0..w {
                let v = (row.wrapping_mul(2654435761) >> (x % 24)) as u8;
                data.extend([v, v.wrapping_mul(3), row as u8, 255]);
            }
        }
        Arc::new(VideoFrame {
            size: PxSize::new(w as u32, h as u32),
            format: PixelFormat::Rgbx,
            data,
        })
    }

    /// A page the wheel scrolls by 20 rows a notch, up to `end`.
    struct Page {
        scroll: Mutex<usize>,
        end: usize,
    }

    impl AutoScroll for Page {
        fn scroll(
            &self,
            _: usize,
            _: PxPoint,
            steps: i32,
        ) -> Result<(), recap_capture::CaptureError> {
            let mut s = self.scroll.lock().unwrap();
            *s = (*s as i64 + steps as i64 * 20).clamp(0, self.end as i64) as usize;
            Ok(())
        }
    }

    #[test]
    fn no_frame_is_taken_until_the_screen_settles() {
        let first: Arc<Mutex<Option<Instant>>> = Arc::default();
        let seen = first.clone();
        let latest = move || {
            seen.lock().unwrap().get_or_insert_with(Instant::now);
            Some(view(0))
        };
        let (tx, rx) = mpsc::channel();
        let began = Instant::now();
        let worker = std::thread::spawn(move || run(&latest, None, rx, &|_| {}));
        std::thread::sleep(SETTLE * 2);
        tx.send(Cmd::Finish(Finish::Editor)).unwrap();
        worker.join().unwrap();
        let first = first
            .lock()
            .unwrap()
            .expect("a frame was taken after settling");
        assert!(first - began >= SETTLE, "{:?}", first - began);
    }

    #[test]
    fn auto_scroll_runs_to_the_end_of_the_page() {
        let page = Arc::new(Page {
            scroll: Mutex::new(0),
            end: 200,
        });
        let (tx, rx) = mpsc::channel();
        let (updates, got) = mpsc::channel();
        let p = page.clone();
        let latest = move || Some(view(*p.scroll.lock().unwrap()));
        let wheel: Wheel = (page.clone(), 0, PxPoint::new(20, 30));
        let worker = std::thread::spawn(move || {
            run(&latest, Some(wheel), rx, &move |u| {
                let _ = updates.send(u);
            })
        });
        tx.send(Cmd::Auto(true)).unwrap();
        let deadline = Instant::now() + Duration::from_secs(10);
        loop {
            match got.recv_timeout(Duration::from_secs(10)).unwrap() {
                Update::Event(Event::AutoEnded) => break,
                Update::Event(e) => panic!("unexpected {e:?}"),
                _ => assert!(Instant::now() < deadline, "never ended"),
            }
        }
        assert_eq!(*page.scroll.lock().unwrap(), 200);
        tx.send(Cmd::Finish(Finish::Editor)).unwrap();
        let finished = loop {
            if let Update::Finished(then, f) = got.recv().unwrap() {
                assert_eq!(then, Finish::Editor);
                break f;
            }
        };
        worker.join().unwrap();
        let (frame, status) = finished.unwrap();
        assert_eq!(frame.size(), PxSize::new(40, 260), "the whole page");
        assert_eq!(status.gaps, 0);
    }
}
