//! Scrolling capture (FEATURES › 09): live frames of one region, taken while the page under
//! it scrolls, put together into one tall image (architecture §04 › Scrolling capture).
//!
//! Real casts are not pixel-exact: fractional scaling resamples text as it scrolls, streams
//! dither, and whatever sits under the pointer changes. So rows are never compared for
//! equality, only for being close.
//!
//! - **Row profiles.** Each row of a frame becomes [`BANDS`] luminance averages across its
//!   width, plus a flag for rows with no detail (blank margin). The rightmost columns are
//!   left out: scroll bars move with the page.
//! - **Fixed rows.** When the page first moves, rows at the top of the region that stayed
//!   the same are the fixed header, and rows at the bottom the footer. They are kept once,
//!   from the first frame, and left out of matching. Until the page moves nothing is fixed.
//! - **Offset, coarse.** A frame's moving rows are slid along the image. Both are reduced to
//!   a few column profiles, averaged over blocks of rows, and each shift is scored by
//!   normalized cross-correlation, which ignores brightness and noise. The best peaks are
//!   the candidates; near the last frame's position first, then anywhere.
//! - **Offset, fine.** Each candidate (and the shifts around it) is checked row by row: the
//!   mean distance between row profiles over at least [`MIN_OVERLAP`] rows, leaving out the
//!   worst fifth (a caret, a hover highlight). Rows without detail on both sides do not
//!   count, so blank margins never cause a match. A shift is taken only when it is close
//!   and no other place fits almost as well; between equals, the last position wins.
//! - **Away from the last position** (another part, a join, a jump past the frame) a fit
//!   must clear more: a lower score, a wider margin over any other place, an eighth of the
//!   frame of overlap with [`MIN_OVERLAP`] rows of detail, and a second check of
//!   [`FINE_BANDS`] profiles, which tell unrelated lines of text apart where 32 bands do
//!   not. Joining late is safe; joining wrong is silent.
//! - **Contrast.** The thresholds are for ordinary pages. On dim text they shrink with the
//!   contrast measured in the first frame, never below a multiple of its noise (see
//!   [`Tune`]).
//! - **Extending.** Rows outside the image are added above or below; rows already there are
//!   kept as first seen, so content that changes in place does not churn the image.
//! - **Gaps.** A frame that matches nowhere starts a new segment, placed in the direction of
//!   the last scroll. Segments merge when a frame at the end of one overlaps another. At
//!   most [`MAX_PARTS`] are kept. [`Stitcher::finish`] keeps the segment the capture started
//!   in.
//!
//! No I/O and no threads: the app feeds frames from a thread of its own.

use std::collections::VecDeque;

use recap_core::{Frame, PixelFormat, PxSize, VideoFrame};

/// Stitching stops at this many device pixels (FEATURES › 09 › Limit).
pub const LIMIT: u32 = 20_000;
/// A frame must share this many rows with the image to be placed on it.
pub const MIN_OVERLAP: u32 = 24;
/// Luminance averages per row.
const BANDS: usize = 32;
/// Coarse profiles per row for the correlation (groups of bands).
const COARSE: usize = 4;
/// A row whose luminance spans no more than this has no detail.
const FLAT_RANGE: u8 = 8;
/// Rows this close (mean luminance difference per band) are the same row: noise, dithering.
const SAME: f32 = 3.0;
/// A shift fits when the rows it lines up differ by at most this much on average.
const ACCEPT: f32 = 10.0;
/// Share of compared rows left out of a fit as outliers (in-place changes).
const TRIM: f32 = 0.2;
/// Rows with detail a fit needs; frames with fewer say nothing.
const MIN_HITS: usize = 6;
/// Another place fitting within `best × NEAR + NEAR_ABS` makes the match ambiguous.
const NEAR: f32 = 1.5;
const NEAR_ABS: f32 = 1.0;
/// Shifts this close to the best are the same peak (fractional scaling blurs it).
const PEAK: i64 = 2;
/// Columns at the right edge left out of row profiles (scroll bars).
const EDGE: u32 = 24;
/// Coarse peaks checked in full per search.
const CANDIDATES: usize = 6;
/// About this many blocks of rows per frame in the coarse search.
const BLOCKS: usize = 128;
/// A match away from the last position (another part, a join, a jump) must clear more:
/// a score of at most this, no other place within `best × STRICT_NEAR + NEAR_ABS`, an
/// overlap of an eighth of the frame (at least [`MIN_OVERLAP`] rows) with
/// [`MIN_OVERLAP`] rows of detail, and a check at [`FINE_BANDS`] under [`FINE_ACCEPT`].
const STRICT_ACCEPT: f32 = 5.0;
const STRICT_NEAR: f32 = 2.0;
/// Luminance averages per row for the check of a match away from the last position: 32
/// bands blur unrelated lines of text into near matches, 128 do not.
const FINE_BANDS: usize = 128;
const FINE_ACCEPT: f32 = 4.0;
/// Rows compared by that check, at most.
const FINE_ROWS: usize = 96;
/// Distance between unrelated rows below which a page counts as low contrast (ordinary
/// text measures 35–50). Such pages get thresholds scaled down by the ratio (see
/// [`Tune`]).
const CONTRAST_REF: f32 = 20.0;
/// Noise between two frames of the same rows, per band, when the first frame has no blank
/// rows to measure it on.
const NOISE_DEFAULT: f32 = 0.5;
/// Parts kept at most; past that a gap drops the oldest part that is neither kept nor
/// current.
const MAX_PARTS: usize = 8;

/// What [`Stitcher::push`] did with a frame.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Push {
    /// New rows were added, or two parts were joined.
    Extended,
    /// Nothing new: the page did not move, moved within what is already captured, or the
    /// frame was unusable (blank, another size).
    Same,
    /// The frame matched nowhere: it starts a part of its own.
    Gap,
    /// Rows were left out: the image is at the size limit.
    Limit,
}

/// Where the last frame sits: in which part, and at which row of the page in that part's
/// coordinates. Changes whenever the page moves.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub struct Position {
    pub segment: u32,
    pub offset: i64,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Status {
    /// What [`Stitcher::finish`] would return now.
    pub size: PxSize,
    /// Fixed rows at the top and bottom of the region, kept once.
    pub header: u32,
    pub footer: u32,
    /// The page has moved since the start (fixed rows are known).
    pub moved: bool,
    /// Parts that are not connected to the one being kept.
    pub gaps: usize,
    /// The last frame lies in the part being kept.
    pub in_start: bool,
    /// The size limit was reached.
    pub limited: bool,
    pub position: Position,
}

mod preview;
mod segment;
mod sig;

use segment::Segment;
use sig::*;

/// Builds the tall image from the frames of one region.
pub struct Stitcher {
    /// Size of every frame.
    size: PxSize,
    limit: u32,
    /// The first frame, for the fixed rows.
    first: Vec<Box<[u8]>>,
    first_sigs: Vec<Sig>,
    /// Header and footer rows, once the page has moved.
    fixed: Option<(u32, u32)>,
    /// In page order; empty until the page first moves.
    segments: Vec<Segment>,
    /// The part the capture started in: the one [`finish`](Self::finish) keeps.
    start: u32,
    current: u32,
    offset: i64,
    /// Direction of the last scroll: 1 down (the default), -1 up.
    dir: i64,
    next_id: u32,
    limited: bool,
    tune: Tune,
}

impl Stitcher {
    /// Start from `first`. `limit` caps the height of the image (device px).
    pub fn new(first: &VideoFrame, limit: u32) -> Self {
        let h = first.size.height as usize;
        let first_sigs = signatures(first, 0..h);
        Self {
            size: first.size,
            limit,
            first: (0..h).map(|y| rgba_row(first, y)).collect(),
            tune: Tune::measure(&first_sigs),
            first_sigs,
            fixed: None,
            segments: Vec::new(),
            start: 0,
            current: 0,
            offset: 0,
            dir: 1,
            next_id: 0,
            limited: false,
        }
    }

    /// Start over from `frame` (Start over).
    pub fn restart(&mut self, frame: &VideoFrame) {
        *self = Self::new(frame, self.limit);
    }

    pub fn push(&mut self, frame: &VideoFrame) -> Push {
        let (w, h) = (self.size.width as usize, self.size.height as usize);
        if frame.size != self.size || frame.data.len() < w * h * 4 {
            return Push::Same;
        }
        match self.fixed {
            None => self.first_move(frame, &signatures(frame, 0..h)),
            Some((top, bottom)) => {
                let band = top as usize..h - bottom as usize;
                let from = band.start;
                self.place_frame(frame, &signatures(frame, band), from)
            }
        }
    }

    /// The page has not moved yet: see whether it did, and which rows stayed put.
    fn first_move(&mut self, frame: &VideoFrame, sigs: &[Sig]) -> Push {
        let h = sigs.len();
        let first = &self.first_sigs;
        let tune = self.tune;
        if sigs.iter().zip(first).all(|(a, b)| a.dist(b) <= tune.same) {
            return Push::Same;
        }
        let mut top = sigs
            .iter()
            .zip(first)
            .take_while(|(a, b)| a.dist(b) <= tune.same)
            .count();
        let mut bottom = sigs
            .iter()
            .rev()
            .zip(first.iter().rev())
            .take_while(|(a, b)| a.dist(b) <= tune.same)
            .count();
        // Blank rows next to the moving part are page margin as likely as not.
        while top > 0 && first[top - 1].flat {
            top -= 1;
        }
        while bottom > 0 && first[h - bottom].flat {
            bottom -= 1;
        }
        if h.saturating_sub(top + bottom) < 2 * MIN_OVERLAP as usize {
            return Push::Same;
        }
        let band = &sigs[top..h - bottom];
        // The profiles decide; the rows are only copied once the move is taken.
        let mut seg = Segment::new(0);
        seg.sigs = first[top..h - bottom].iter().copied().collect();
        // Every shift with enough overlap is within a frame of 0: a near search.
        let at = seg
            .valid(band.len() as i64)
            .and_then(|valid| seg.search(band, valid, Some(0), tune.near()));
        if at == Some(0) || (at.is_none() && !informative(band)) {
            // Something changed in place (a caret, an animation), or the frame says nothing.
            return Push::Same;
        }
        seg.rows = self.first[top..h - bottom].iter().cloned().collect();
        self.fixed = Some((top as u32, bottom as u32));
        self.segments = vec![seg];
        self.start = 0;
        self.current = 0;
        self.offset = 0;
        self.next_id = 1;
        match at {
            Some(d) => self.place(0, d, frame, band, top, &[]),
            None => self.gap(frame, band, top),
        }
    }

    fn index_of(&self, id: u32) -> usize {
        self.segments
            .iter()
            .position(|s| s.id == id)
            .expect("segment ids are kept in step")
    }

    fn place_frame(&mut self, frame: &VideoFrame, band: &[Sig], from: usize) -> Push {
        let cur = self.index_of(self.current);
        if let Some(d) = self.locate(cur, frame, band, from, Some(self.offset)) {
            return self.place(cur, d, frame, band, from, &[]);
        }
        // Then the other parts, nearest first.
        let mut others: Vec<usize> = (0..self.segments.len()).filter(|&i| i != cur).collect();
        others.sort_by_key(|&i| i.abs_diff(cur));
        // Parts that did not fit: unchanged when the frame is placed, so not tried again.
        let mut tried = Vec::new();
        for i in others {
            if let Some(d) = self.locate(i, frame, band, from, None) {
                return self.place(i, d, frame, band, from, &tried);
            }
            tried.push(self.segments[i].id);
        }
        if !informative(band) {
            return Push::Same;
        }
        self.gap(frame, band, from)
    }

    /// Where `band` (rows `from..` of `frame`) fits on segment `i`, if exactly one place
    /// fits clearly. Near: the shifts within a frame of `hint` (where the last frame was).
    /// Only when nothing fits there, far: the whole segment, without the hint, since the
    /// last position says nothing about where a jump lands. A far match is more likely
    /// chance than the page, so it must score at most [`STRICT_ACCEPT`] with a wider
    /// margin, overlap by an eighth of the frame with [`MIN_OVERLAP`] rows of detail, and
    /// hold at [`FINE_BANDS`].
    fn locate(
        &self,
        i: usize,
        frame: &VideoFrame,
        band: &[Sig],
        from: usize,
        hint: Option<i64>,
    ) -> Option<i64> {
        let seg = &self.segments[i];
        let tune = &self.tune;
        let n = band.len() as i64;
        let valid = seg.valid(n)?;
        if let Some(h) = hint {
            let window = ((h - n).max(valid.0), (h + n).min(valid.1));
            if window.0 <= window.1 {
                if let Some(d) = seg.search(band, window, hint, tune.near()) {
                    return Some(d);
                }
                if window == valid {
                    return None;
                }
            }
        }
        let d = seg.search(band, valid, None, tune.far())?;
        let (lo, hi) = seg.overlap(n, d);
        let far_ok = hi - lo >= (n / 8).max(MIN_OVERLAP as i64)
            && seg.detail(band, d) >= MIN_OVERLAP as usize
            && self.fine_fit(seg, frame, from, (lo, hi), d);
        far_ok.then_some(d)
    }

    /// Whether the band (rows `from..` of `frame`) really shows the same page as `seg` when
    /// placed at `d`, compared at [`FINE_BANDS`] on up to [`FINE_ROWS`] rows of their overlap,
    /// band rows `lo..hi`.
    fn fine_fit(
        &self,
        seg: &Segment,
        frame: &VideoFrame,
        from: usize,
        (lo, hi): (i64, i64),
        d: i64,
    ) -> bool {
        let span = (hi - lo) as usize;
        let w = frame.size.width as usize * 4;
        let used = profiled(frame.size.width) * 4;
        let rgb = frame.format.rgb_offsets();
        let step = span.div_ceil(FINE_ROWS).max(1);
        let mut dists = Vec::with_capacity(FINE_ROWS);
        for i in (lo as usize..hi as usize).step_by(step) {
            let y = from + i;
            let (a, a_flat) = profile::<FINE_BANDS>(&frame.data[y * w..y * w + used], rgb);
            let row = &seg.rows[(d + i as i64 - seg.top) as usize];
            let (b, b_flat) = profile::<FINE_BANDS>(&row[..used], PixelFormat::Rgba.rgb_offsets());
            if !(a_flat && b_flat) {
                dists.push(band_dist(&a, &b));
            }
        }
        trimmed_mean(&mut dists).is_some_and(|m| m <= self.tune.fine)
    }

    /// Rows a segment of `len` rows may still grow by.
    fn room(&self, len: u32) -> u32 {
        let (top, bottom) = self.fixed.unwrap_or((0, 0));
        self.limit.saturating_sub(top + bottom + len)
    }

    /// `band` (rows `from..` of `frame`) sits at page row `d` of segment `i`. `tried`: parts
    /// (ids) already found not to fit this frame.
    fn place(
        &mut self,
        i: usize,
        d: i64,
        frame: &VideoFrame,
        band: &[Sig],
        from: usize,
        tried: &[u32],
    ) -> Push {
        let n = band.len() as i64;
        let (top, bottom) = (self.segments[i].top, self.segments[i].bottom());
        let same_part = self.segments[i].id == self.current;
        if same_part && d != self.offset {
            self.dir = (d - self.offset).signum();
        }
        // Frame rows 0..above lie above the segment, below..n under it.
        let above = (top - d).clamp(0, n) as u32;
        let below = (bottom - d).clamp(0, n) as u32;
        let (need_above, need_below) = (above, n as u32 - below);
        let room = self.room(self.segments[i].len());
        let (take_above, take_below) = if self.dir >= 0 {
            let b = need_below.min(room);
            (need_above.min(room - b), b)
        } else {
            let a = need_above.min(room);
            (a, need_below.min(room - a))
        };
        let seg = &mut self.segments[i];
        for k in below..below + take_below {
            seg.push_back(rgba_row(frame, from + k as usize), band[k as usize]);
        }
        for k in (above - take_above..above).rev() {
            seg.push_front(rgba_row(frame, from + k as usize), band[k as usize]);
        }
        self.current = seg.id;
        self.offset = d;
        // Another part is looked for only when the frame reaches an end of this one. A
        // frame inside it shows rows that were compared with the other parts when they
        // were added; it could differ from them now (an image that has loaded since), but
        // searching every frame would cost a full search per part while scrolling back.
        let at_end = d <= seg.top || d + n >= seg.bottom();
        let clipped = take_above < need_above || take_below < need_below;
        let merged = at_end && self.merge(frame, band, from, d, tried);
        if clipped {
            self.limited = true;
            Push::Limit
        } else if take_above + take_below > 0 || merged {
            Push::Extended
        } else {
            Push::Same
        }
    }

    /// Join every other segment that the frame at `d` in the current one also overlaps.
    /// Every other part is tried, not only those on one side: a gap left by a refused
    /// match (content that loaded in place) overlaps the part before it. Parts in `tried` are
    /// skipped: they were searched for this frame already.
    fn merge(
        &mut self,
        frame: &VideoFrame,
        band: &[Sig],
        from: usize,
        d: i64,
        tried: &[u32],
    ) -> bool {
        let cur = self.index_of(self.current);
        let found: Vec<(u32, i64)> = (0..self.segments.len())
            .filter(|&i| i != cur && !tried.contains(&self.segments[i].id))
            .filter_map(|i| {
                let at = self.locate(i, frame, band, from, None)?;
                Some((self.segments[i].id, d - at))
            })
            .collect();
        for &(id, delta) in &found {
            let other = self.segments.remove(self.index_of(id));
            let into = self.index_of(self.current);
            let mut room = self.room(self.segments[into].len());
            let seg = &mut self.segments[into];
            let (top, bottom) = (seg.top, seg.bottom());
            // `other`'s row k is page row other.top + k + delta here.
            let at = |k: usize| other.top + k as i64 + delta;
            let mut rows: Vec<(Box<[u8]>, Sig)> = other.rows.into_iter().zip(other.sigs).collect();
            for (k, (row, sig)) in rows.iter_mut().enumerate() {
                if at(k) >= bottom && room > 0 {
                    seg.push_back(std::mem::take(row), *sig);
                    room -= 1;
                }
            }
            // Above the current top, nearest first.
            for (k, (row, sig)) in rows.iter_mut().enumerate().rev() {
                if at(k) < top && room > 0 {
                    seg.push_front(std::mem::take(row), *sig);
                    room -= 1;
                }
            }
            if id == self.start {
                self.start = self.current;
            }
        }
        !found.is_empty()
    }

    /// A frame that fits nowhere: a part of its own, after the current one in the
    /// direction of the last scroll.
    fn gap(&mut self, frame: &VideoFrame, band: &[Sig], from: usize) -> Push {
        if self.segments.len() >= MAX_PARTS
            && let Some(old) = self
                .segments
                .iter()
                .filter(|s| s.id != self.start && s.id != self.current)
                .map(|s| s.id)
                .min()
        {
            self.segments.remove(self.index_of(old));
        }
        let mut seg = Segment::new(self.next_id);
        self.next_id += 1;
        for (k, s) in band.iter().enumerate() {
            seg.push_back(rgba_row(frame, from + k), *s);
        }
        let cur = self.index_of(self.current);
        let at = if self.dir >= 0 { cur + 1 } else { cur };
        self.current = seg.id;
        self.offset = 0;
        self.segments.insert(at, seg);
        Push::Gap
    }

    pub fn status(&self) -> Status {
        let (header, footer) = self.fixed.unwrap_or((0, 0));
        Status {
            size: self.finish_size(),
            header,
            footer,
            moved: self.fixed.is_some(),
            gaps: self.segments.len().saturating_sub(1),
            in_start: self.current == self.start,
            limited: self.limited,
            position: Position {
                segment: self.current,
                offset: self.offset,
            },
        }
    }

    fn finish_size(&self) -> PxSize {
        match self.fixed {
            None => self.size,
            Some((top, bottom)) => {
                let kept = self.segments[self.index_of(self.start)].len();
                PxSize::new(self.size.width, top + kept + bottom)
            }
        }
    }

    /// The image: the header, the part the capture started in, the footer.
    pub fn finish(&self) -> Frame {
        let size = self.finish_size();
        let mut data = Vec::with_capacity(size.width as usize * size.height as usize * 4);
        match self.fixed {
            None => self.first.iter().for_each(|r| data.extend_from_slice(r)),
            Some((top, bottom)) => {
                let h = self.first.len();
                let kept = &self.segments[self.index_of(self.start)];
                for r in self.first[..top as usize]
                    .iter()
                    .chain(&kept.rows)
                    .chain(&self.first[h - bottom as usize..])
                {
                    data.extend_from_slice(r);
                }
            }
        }
        Frame::new(size, data).expect("rows are frame-wide")
    }
}

/// Whether a frame's rows can be matched at all (a blank stretch of page cannot).
fn informative(band: &[Sig]) -> bool {
    band.iter().filter(|s| !s.flat).count() >= MIN_HITS
}

#[cfg(test)]
mod tests {
    use recap_core::PixelFormat;

    use super::*;
    use crate::preview::{PURPLE, RED};

    const W: u32 = 120;

    /// Row `y` of a long page: textured rows with a blank 20-row margin every 80 rows.
    fn page_row(y: i64) -> Vec<u8> {
        if y.rem_euclid(80) >= 60 {
            return [250, 250, 252, 255].repeat(W as usize);
        }
        (0..W as i64)
            .flat_map(|x| {
                let mut v = (y * 7919 + (x / 6) * 104_729) as u64;
                v = v.wrapping_mul(0x9e37_79b9_7f4a_7c15);
                v ^= v >> 31;
                [v as u8, (v >> 8) as u8, (v >> 16) as u8, 255]
            })
            .collect()
    }

    /// A fixed row of the app around the page (a toolbar, a status bar).
    fn chrome_row(y: u32, tone: u8) -> Vec<u8> {
        (0..W)
            .flat_map(|x| [tone, (x * 2) as u8, (y * 9) as u8, 255])
            .collect()
    }

    struct Shot {
        h: u32,
        header: u32,
        footer: u32,
    }

    impl Shot {
        const PLAIN: Shot = Shot {
            h: 100,
            header: 0,
            footer: 0,
        };

        fn band(&self) -> u32 {
            self.h - self.header - self.footer
        }

        fn rows(&self, scroll: i64) -> Vec<u8> {
            let mut d = Vec::new();
            (0..self.header).for_each(|y| d.extend(chrome_row(y, 30)));
            (0..self.band() as i64).for_each(|y| d.extend(page_row(scroll + y)));
            (0..self.footer).for_each(|y| d.extend(chrome_row(y, 200)));
            d
        }

        fn at(&self, scroll: i64) -> VideoFrame {
            VideoFrame {
                size: PxSize::new(W, self.h),
                format: PixelFormat::Rgba,
                data: self.rows(scroll),
            }
        }

        /// What a capture of page rows `from..to` should give.
        fn expected(&self, from: i64, to: i64) -> Vec<u8> {
            let mut d = Vec::new();
            (0..self.header).for_each(|y| d.extend(chrome_row(y, 30)));
            (from..to).for_each(|y| d.extend(page_row(y)));
            (0..self.footer).for_each(|y| d.extend(chrome_row(y, 200)));
            d
        }
    }

    fn run(shot: &Shot, scrolls: &[i64]) -> (Stitcher, Vec<Push>) {
        let mut s = Stitcher::new(&shot.at(scrolls[0]), LIMIT);
        let pushes = scrolls[1..].iter().map(|&y| s.push(&shot.at(y))).collect();
        (s, pushes)
    }

    fn assert_image(s: &Stitcher, shot: &Shot, from: i64, to: i64) {
        let f = s.finish();
        let rows = (to - from) as u32 + shot.header + shot.footer;
        assert_eq!(f.size(), PxSize::new(W, rows), "size");
        assert!(f.data() == shot.expected(from, to).as_slice(), "pixels");
        assert_eq!(s.status().size, f.size());
    }

    #[test]
    fn scrolling_down_extends_the_image() {
        let shot = Shot::PLAIN;
        let steps: Vec<i64> = (0..=10).map(|i| i * 30).collect();
        let (s, pushes) = run(&shot, &steps);
        assert!(pushes.iter().all(|p| *p == Push::Extended), "{pushes:?}");
        assert_image(&s, &shot, 0, 400);
        let st = s.status();
        assert!(st.moved && st.in_start);
        assert_eq!((st.gaps, st.header, st.footer), (0, 0, 0));
    }

    #[test]
    fn scrolling_back_up_is_harmless() {
        let shot = Shot::PLAIN;
        let (s, pushes) = run(
            &shot,
            &[
                300, 340, 380, 400, 360, 320, 280, 240, 200, 160, 120, 80, 40, 0,
            ],
        );
        assert!(!pushes.contains(&Push::Gap), "{pushes:?}");
        assert_eq!(pushes[4], Push::Same, "back over captured rows");
        assert_image(&s, &shot, 0, 500);
    }

    #[test]
    fn exactly_the_minimum_overlap_matches() {
        let shot = Shot::PLAIN;
        // Frames are 100 rows: 76 down leaves 24 shared rows, 77 leaves 23.
        let (s, pushes) = run(&shot, &[0, 76]);
        assert_eq!(pushes, [Push::Extended]);
        assert_image(&s, &shot, 0, 176);
        let (s, pushes) = run(&shot, &[0, 77]);
        assert_eq!(pushes, [Push::Gap]);
        assert_image(&s, &shot, 0, 100);
    }

    #[test]
    fn fixed_header_and_footer_are_kept_once() {
        let shot = Shot {
            h: 120,
            header: 15,
            footer: 10,
        };
        let (s, pushes) = run(&shot, &[0, 30, 60, 90]);
        assert!(pushes.iter().all(|p| *p == Push::Extended), "{pushes:?}");
        let st = s.status();
        assert_eq!((st.header, st.footer), (15, 10));
        assert_image(&s, &shot, 0, 90 + shot.band() as i64);
    }

    #[test]
    fn nothing_is_fixed_until_the_page_moves() {
        let shot = Shot {
            h: 120,
            header: 15,
            footer: 0,
        };
        let (s, pushes) = run(&shot, &[0, 0, 0]);
        assert_eq!(pushes, [Push::Same, Push::Same]);
        let st = s.status();
        assert!(!st.moved);
        assert_eq!(st.header, 0);
        assert_eq!(s.finish().data(), shot.at(0).data.as_slice());
    }

    #[test]
    fn blank_frames_are_ignored() {
        let shot = Shot::PLAIN;
        let blank = VideoFrame {
            size: PxSize::new(W, 100),
            format: PixelFormat::Rgba,
            data: [250, 250, 252, 255].repeat((W * 100) as usize),
        };
        let mut s = Stitcher::new(&shot.at(0), LIMIT);
        assert_eq!(s.push(&shot.at(40)), Push::Extended);
        assert_eq!(s.push(&blank), Push::Same, "a blank stretch says nothing");
        assert_eq!(s.status().gaps, 0);
        assert_eq!(s.push(&shot.at(80)), Push::Extended);
        assert_image(&s, &shot, 0, 180);
    }

    #[test]
    fn blank_margins_never_match_on_their_own() {
        // Frames mostly blank margin with a little content: the margin alone must not place
        // them, so a frame too far away is a gap, not a wrong match.
        let shot = Shot {
            h: 60,
            header: 0,
            footer: 0,
        };
        // Both frames have the blank margin at rows 10..30; nothing else is shared.
        let (s, pushes) = run(&shot, &[50, 210]);
        assert_eq!(pushes, [Push::Gap]);
        assert_image(&s, &shot, 50, 110);
    }

    #[test]
    fn content_that_changes_in_place_keeps_its_first_look() {
        let shot = Shot::PLAIN;
        let mut s = Stitcher::new(&shot.at(0), LIMIT);
        assert_eq!(s.push(&shot.at(30)), Push::Extended);
        // A caret blinking at page row 50: rows already captured stay as first seen.
        let mut caret = shot.at(30);
        let i = ((50 - 30) * W as usize + 10) * 4;
        caret.data[i..i + 8].copy_from_slice(&[0; 8]);
        assert_eq!(s.push(&caret), Push::Same);
        assert_image(&s, &shot, 0, 130);
    }

    #[test]
    fn a_moving_scroll_bar_does_not_spoil_matching() {
        let shot = Shot::PLAIN;
        let thumb = |scroll: i64| {
            let mut f = shot.at(scroll);
            let top = (scroll / 4) as usize;
            for y in top..(top + 30).min(100) {
                for x in W as usize - 8..W as usize {
                    let i = (y * W as usize + x) * 4;
                    f.data[i..i + 4].copy_from_slice(&[90, 90, 90, 255]);
                }
            }
            f
        };
        let mut s = Stitcher::new(&thumb(0), LIMIT);
        for y in [30, 60, 90, 120] {
            assert_eq!(s.push(&thumb(y)), Push::Extended, "at {y}");
        }
        assert_eq!(s.status().size, PxSize::new(W, 220));
    }

    #[test]
    fn a_gap_closes_when_frames_connect_the_parts() {
        let shot = Shot::PLAIN;
        let (s, pushes) = run(&shot, &[0, 30, 260]);
        assert_eq!(pushes[1], Push::Gap);
        let st = s.status();
        assert_eq!(st.gaps, 1);
        assert!(!st.in_start);
        // Scrolling back up slowly fills it in.
        let (s, pushes) = run(&shot, &[0, 30, 260, 220, 180, 140, 100]);
        assert_eq!(pushes.last(), Some(&Push::Extended), "{pushes:?}");
        let st = s.status();
        assert_eq!(st.gaps, 0, "{pushes:?}");
        assert!(st.in_start);
        assert_image(&s, &shot, 0, 360);
    }

    #[test]
    fn a_gap_upwards_goes_above() {
        let shot = Shot::PLAIN;
        // At 320 the frame shares 40 rows with the first part, half of them blank margin:
        // too little to join on away from the last position. At 360 it shares 80.
        let (s, pushes) = run(
            &shot,
            &[400, 380, 0, 40, 80, 120, 160, 200, 240, 280, 320, 360],
        );
        assert_eq!(s.status().gaps, 0, "{pushes:?}");
        assert_image(&s, &shot, 0, 500);
    }

    #[test]
    fn finishing_with_a_gap_keeps_the_start() {
        let shot = Shot::PLAIN;
        let (s, pushes) = run(&shot, &[0, 30, 400, 430]);
        assert_eq!(pushes, [Push::Extended, Push::Gap, Push::Extended]);
        let st = s.status();
        assert_eq!(st.gaps, 1);
        assert!(!st.in_start);
        assert_image(&s, &shot, 0, 130);
    }

    #[test]
    fn the_limit_stops_stitching() {
        let shot = Shot::PLAIN;
        let mut s = Stitcher::new(&shot.at(0), 250);
        let pushes: Vec<Push> = (1..=8).map(|i| s.push(&shot.at(i * 50))).collect();
        assert!(pushes.contains(&Push::Limit), "{pushes:?}");
        assert!(s.status().limited);
        assert_image(&s, &shot, 0, 250);
    }

    #[test]
    fn restart_starts_from_the_frame() {
        let shot = Shot::PLAIN;
        let (mut s, _) = run(&shot, &[0, 40, 80]);
        s.restart(&shot.at(200));
        assert!(!s.status().moved);
        assert_eq!(s.push(&shot.at(230)), Push::Extended);
        assert_image(&s, &shot, 200, 330);
    }

    #[test]
    fn frames_of_another_size_are_ignored() {
        let shot = Shot::PLAIN;
        let mut s = Stitcher::new(&shot.at(0), LIMIT);
        let other = Shot {
            h: 90,
            ..Shot::PLAIN
        };
        assert_eq!(s.push(&other.at(30)), Push::Same);
        assert_image(&s, &shot, 0, 100);
    }

    #[test]
    fn bgrx_frames_come_out_as_rgba() {
        let to_bgrx = |f: VideoFrame| VideoFrame {
            format: PixelFormat::Bgrx,
            data: f
                .data
                .as_chunks::<4>()
                .0
                .iter()
                .flat_map(|p| [p[2], p[1], p[0], 7])
                .collect(),
            ..f
        };
        let shot = Shot::PLAIN;
        let mut s = Stitcher::new(&to_bgrx(shot.at(0)), LIMIT);
        assert_eq!(s.push(&to_bgrx(shot.at(40))), Push::Extended);
        assert_image(&s, &shot, 0, 140);
    }

    #[test]
    fn the_preview_fits_and_marks_gaps() {
        let shot = Shot::PLAIN;
        let (s, _) = run(&shot, &[0, 30, 60, 300]);
        let p = s.preview(PxSize::new(60, 400));
        assert!(p.width() <= 60 && p.height() <= 400);
        assert_eq!(p.width(), 60, "wide enough to fill the width");
        let red = p.data().as_chunks::<4>().0.iter().any(|px| px[..3] == RED);
        let purple = p
            .data()
            .as_chunks::<4>()
            .0
            .iter()
            .any(|px| px[..3] == PURPLE);
        assert!(red && purple, "a gap band and the current frame");
        // Small enough already: not enlarged.
        let (s, _) = run(&shot, &[0]);
        assert_eq!(s.preview(PxSize::new(500, 500)).size(), PxSize::new(W, 100));
    }

    // ----- Frames like a real cast: text, fractional scrolling, noise, hover ------------

    const TW: u32 = 400;
    const TH: u32 = 300;

    fn mix(mut v: u64) -> u64 {
        v = v.wrapping_mul(0x9e37_79b9_7f4a_7c15);
        v ^= v >> 29;
        v.wrapping_mul(0xbf58_476d_1ce4_e5b9)
    }

    /// A text page `width` wide, glyphs `fg` on `bg`: 20-row lines of word-like glyph
    /// blocks, a picture every 15 lines.
    #[derive(Clone, Copy)]
    struct Page {
        width: u32,
        fg: f64,
        bg: f64,
    }

    impl Page {
        const DEFAULT: Page = Page {
            width: TW,
            fg: 40.0,
            bg: 246.0,
        };

        fn px(&self, x: u32, y: i64) -> f64 {
            let line = y.div_euclid(20);
            let r = y.rem_euclid(20);
            if line.rem_euclid(15) == 7 {
                // A picture: a smooth gradient with a pattern.
                return 60.0 + ((x as f64 / 9.0).sin() * 40.0) + (y as f64 / 7.0).cos() * 40.0;
            }
            if !(4..16).contains(&r) {
                return self.bg;
            }
            let h = mix(line as u64);
            let words = 3 + (h % 8) as u32;
            let len = 40 + (h >> 8) % ((self.width as u64 - 80) / 2);
            if x as u64 >= len * 2 || (x / (self.width / words)) % 5 == 4 {
                return self.bg;
            }
            let glyph = mix(h ^ ((x / 4) as u64) << 20 ^ ((r / 3) as u64) << 40);
            if glyph.is_multiple_of(3) {
                self.fg
            } else {
                self.bg
            }
        }

        /// The page seen at a fractional scroll through a region `height` rows tall, as
        /// the compositor would resample it, with per-frame noise and a hover highlight at
        /// frame rows `hover`.
        fn frame(
            &self,
            height: u32,
            scroll: f64,
            seed: u64,
            hover: Option<std::ops::Range<u32>>,
        ) -> VideoFrame {
            let w = self.width;
            let mut data = Vec::with_capacity((w * height * 4) as usize);
            for r in 0..height {
                let y = scroll + r as f64;
                let (y0, t) = (y.floor() as i64, y - y.floor());
                for x in 0..w {
                    let mut v = self.px(x, y0) * (1.0 - t) + self.px(x, y0 + 1) * t;
                    if hover.as_ref().is_some_and(|h| h.contains(&r)) && (80..320).contains(&x) {
                        v = v * 0.85 + 20.0;
                    }
                    let noise = (mix(seed ^ ((r as u64) << 32) ^ x as u64) % 5) as f64 - 2.0;
                    let v = (v + noise).clamp(0.0, 255.0) as u8;
                    data.extend([v, v, v, 255]);
                }
            }
            VideoFrame {
                size: PxSize::new(w, height),
                format: PixelFormat::Rgbx,
                data,
            }
        }
    }

    /// The page seen at a fractional scroll, as the compositor would resample it, with
    /// per-frame noise and a hover highlight at frame rows `hover`.
    fn real_frame(scroll: f64, seed: u64, hover: Option<std::ops::Range<u32>>) -> VideoFrame {
        Page::DEFAULT.frame(TH, scroll, seed, hover)
    }

    /// For each 50-row chunk of the image, the shift (within ±6) at which it best matches
    /// the page, starting from page row `from`.
    fn alignment(f: &Frame, from: i64) -> Vec<i64> {
        let lum = |y: u32, x: u32| f.data()[((y * TW + x) * 4) as usize] as f64;
        (0..f.height() / 50)
            .map(|c| {
                (-6i64..=6)
                    .min_by_key(|&k| {
                        let mut e = 0.0;
                        for y in c * 50..c * 50 + 50 {
                            for x in (0..TW - 30).step_by(3) {
                                e += (lum(y, x) - Page::DEFAULT.px(x, from + y as i64 + k)).abs();
                            }
                        }
                        e as i64
                    })
                    .unwrap()
            })
            .collect()
    }

    #[test]
    fn fractional_scrolling_with_noise_stays_aligned() {
        let mut s = Stitcher::new(&real_frame(0.0, 1, None), LIMIT);
        let mut scroll = 0.0;
        let mut pushes = Vec::new();
        for i in 0..40 {
            // 1.25× scaling: every notch moves 37.5 device px.
            scroll += 37.5;
            pushes.push(s.push(&real_frame(scroll, i + 2, None)));
        }
        assert!(!pushes.contains(&Push::Gap), "{pushes:?}");
        let f = s.finish();
        let want = TH as f64 + scroll;
        assert!(
            (f.height() as f64 - want).abs() <= 3.0,
            "{} vs {want}",
            f.height()
        );
        let a = alignment(&f, 0);
        assert!(a.iter().all(|k| k.abs() <= 1), "drift: {a:?}");
        assert_eq!(s.status().gaps, 0);
    }

    #[test]
    fn noise_alone_is_not_movement() {
        let mut s = Stitcher::new(&real_frame(100.0, 1, None), LIMIT);
        for i in 0..5 {
            assert_eq!(s.push(&real_frame(100.0, i + 2, None)), Push::Same);
        }
        assert!(!s.status().moved);
    }

    #[test]
    fn a_hover_highlight_under_the_pointer_does_not_break_matching() {
        // Auto-scroll keeps the pointer in the middle of the region: whatever is under it
        // lights up, in every frame, at the same place.
        let hover = || Some(140..160);
        let mut s = Stitcher::new(&real_frame(0.0, 1, hover()), LIMIT);
        let mut pushes = Vec::new();
        for i in 1..=20 {
            pushes.push(s.push(&real_frame(i as f64 * 45.0, i + 1, hover())));
        }
        assert!(pushes.iter().all(|p| *p == Push::Extended), "{pushes:?}");
        let f = s.finish();
        assert_eq!(f.height(), TH + 20 * 45);
        assert!(alignment(&f, 0).iter().all(|k| *k == 0));
    }

    #[test]
    fn slow_and_fast_scrolling_back_up_stays_in_place() {
        let mut s = Stitcher::new(&real_frame(0.0, 1, None), LIMIT);
        let path = [
            12.0, 30.0, 90.0, 200.0, 420.0, 600.0, 520.0, 300.0, 60.0, 250.0, 700.0,
        ];
        let pushes: Vec<Push> = path
            .iter()
            .enumerate()
            .map(|(i, &y)| s.push(&real_frame(y, i as u64 + 7, None)))
            .collect();
        assert!(!pushes.contains(&Push::Gap), "{pushes:?}");
        let f = s.finish();
        assert_eq!(f.height(), TH + 700);
        assert!(alignment(&f, 0).iter().all(|k| k.abs() <= 1));
    }

    #[test]
    fn a_jump_past_the_frame_is_a_gap_not_a_wrong_match() {
        let mut s = Stitcher::new(&real_frame(0.0, 1, None), LIMIT);
        assert_eq!(s.push(&real_frame(100.0, 2, None)), Push::Extended);
        assert_eq!(s.push(&real_frame(1500.0, 3, None)), Push::Gap);
        assert_eq!(s.status().gaps, 1);
        assert_eq!(s.finish().height(), TH + 100);
    }

    #[test]
    fn a_part_after_a_jump_never_joins_unrelated_rows() {
        // Wide bands blur lines of text into much the same profile; a join that is not
        // near the last position must not take one stretch of text for another.
        let page = Page {
            width: 1200,
            ..Page::DEFAULT
        };
        let h = 300;
        let mut s = Stitcher::new(&page.frame(h, 0.0, 1, None), LIMIT);
        let mut seed = 2;
        for i in 1..=30 {
            s.push(&page.frame(h, i as f64 * 100.0, seed, None));
            seed += 1;
        }
        for i in 0..40 {
            s.push(&page.frame(h, 20_000.0 + i as f64 * 100.0, seed, None));
            seed += 1;
        }
        let st = s.status();
        assert_eq!(st.gaps, 1);
        assert!(!st.in_start);
        assert_eq!(s.finish().height(), h + 3000);
    }

    #[test]
    fn low_contrast_text_is_never_stitched_wrong_in_silence() {
        for (fg, bg, readable) in [(70.0, 40.0, true), (55.0, 40.0, true), (48.0, 40.0, false)] {
            let page = Page {
                fg,
                bg,
                ..Page::DEFAULT
            };
            let mut s = Stitcher::new(&page.frame(TH, 0.0, 1, None), LIMIT);
            for i in 1..=40 {
                s.push(&page.frame(TH, i as f64 * 37.5, i + 1, None));
            }
            let st = s.status();
            let height = s.finish().height();
            let right = height == TH + 1500 && st.gaps == 0;
            if readable {
                assert!(right, "{fg} on {bg}: {height} px, {} gaps", st.gaps);
            } else {
                // Two grey levels of glyph per band are as much as the noise: matching
                // may fail, but then it says so.
                assert!(right || st.gaps > 0, "{fg} on {bg}: {height} px, no gap");
            }
        }
    }

    #[test]
    fn the_last_position_never_wins_with_a_fit_that_fails() {
        // A band of 100 rows of varying grey. The segment holds it 9 grey levels lighter at
        // 0 (fits: 9 is within ACCEPT), other rows, then 14 lighter at 300 (fails, but
        // within 9 × NEAR + NEAR_ABS of the best). Several places come close, and the
        // last position is 300: it must not be taken for being there.
        let row = |v: u32| Sig {
            bands: [v as u8; BANDS],
            flat: false,
        };
        let band: Vec<Sig> = (0..100).map(|i| row(50 + (mix(i) % 100) as u32)).collect();
        let mut seg = Segment::new(0);
        seg.sigs
            .extend((0..100).map(|i| row(59 + (mix(i) % 100) as u32)));
        seg.sigs
            .extend((0..200).map(|i| row(200 - (mix(i + 1000) % 120) as u32)));
        seg.sigs
            .extend((0..100).map(|i| row(64 + (mix(i) % 100) as u32)));
        let valid = seg.valid(100).unwrap();
        let rules = |accept| Rules {
            accept,
            near: NEAR,
            near_abs: NEAR_ABS,
        };
        assert_eq!(seg.search(&band, valid, Some(300), rules(ACCEPT)), None);
        // Within ACCEPT, the last position does settle it.
        assert_eq!(seg.search(&band, valid, Some(300), rules(15.0)), Some(300));
    }

    #[test]
    fn thresholds_follow_the_page_contrast() {
        let ordinary = Tune::measure(&signatures(&real_frame(0.0, 1, None), 0..TH as usize));
        assert_eq!(
            (ordinary.same, ordinary.accept, ordinary.strict),
            (SAME, ACCEPT, STRICT_ACCEPT)
        );
        let dim = Page {
            fg: 70.0,
            bg: 40.0,
            ..Page::DEFAULT
        };
        let dim = Tune::measure(&signatures(&dim.frame(TH, 0.0, 1, None), 0..TH as usize));
        assert!(dim.same < SAME && dim.accept < ACCEPT, "{dim:?}");
        // Never below the noise: the frames carry ±2 grey levels.
        assert!(dim.same >= 1.0, "{dim:?}");
    }

    #[test]
    fn parts_are_capped() {
        let mut s = Stitcher::new(&real_frame(0.0, 1, None), LIMIT);
        assert_eq!(s.push(&real_frame(100.0, 2, None)), Push::Extended);
        for i in 0..20 {
            let far = 5000.0 + i as f64 * 3000.0;
            assert_eq!(s.push(&real_frame(far, i + 3, None)), Push::Gap);
        }
        let st = s.status();
        assert_eq!(st.gaps, MAX_PARTS - 1);
        // The part the capture started in is never the one dropped.
        assert_eq!(s.finish().height(), TH + 100);
        assert!(alignment(&s.finish(), 0).iter().all(|k| k.abs() <= 1));
    }
}
