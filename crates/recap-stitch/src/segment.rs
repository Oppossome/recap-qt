//! A connected run of page rows, and finding where a frame's rows fit in it.

use super::*;

/// A connected run of page rows.
pub(crate) struct Segment {
    /// Stable while segments come and go, so a [`Position`] stays meaningful.
    pub(crate) id: u32,
    /// Page coordinate of `rows[0]`; drops as rows are added above.
    pub(crate) top: i64,
    pub(crate) rows: VecDeque<Box<[u8]>>,
    pub(crate) sigs: VecDeque<Sig>,
}

impl Segment {
    pub(crate) fn new(id: u32) -> Self {
        Self {
            id,
            top: 0,
            rows: VecDeque::new(),
            sigs: VecDeque::new(),
        }
    }

    pub(crate) fn len(&self) -> u32 {
        self.sigs.len() as u32
    }

    pub(crate) fn bottom(&self) -> i64 {
        self.top + self.sigs.len() as i64
    }

    pub(crate) fn push_back(&mut self, row: Box<[u8]>, sig: Sig) {
        self.rows.push_back(row);
        self.sigs.push_back(sig);
    }

    pub(crate) fn push_front(&mut self, row: Box<[u8]>, sig: Sig) {
        self.top -= 1;
        self.rows.push_front(row);
        self.sigs.push_front(sig);
    }

    /// Rows `lo..hi` of a band of `n` rows that lie on this segment when its row 0 sits at
    /// page coordinate `d`.
    pub(crate) fn overlap(&self, n: i64, d: i64) -> (i64, i64) {
        ((self.top - d).clamp(0, n), (self.bottom() - d).clamp(0, n))
    }

    /// How badly `band` fits when its row 0 sits at page coordinate `d`: the mean profile
    /// distance of the rows it lines up, leaving out the worst [`TRIM`]. `None` when the
    /// overlap is too short or has too little detail to say.
    pub(crate) fn score(&self, band: &[Sig], d: i64, buf: &mut Vec<f32>) -> Option<f32> {
        let (lo, hi) = self.overlap(band.len() as i64, d);
        if hi - lo < MIN_OVERLAP as i64 {
            return None;
        }
        buf.clear();
        buf.extend(self.lined_up(band, d).map(|(a, b)| a.dist(b)));
        trimmed_mean(buf)
    }

    /// Shifts in `from..=to` worth checking in full: peaks of the normalized
    /// cross-correlation between `band` and this segment, both averaged over blocks of
    /// `step` rows, tried every `step` rows (in line with `align`). Best first.
    pub(crate) fn coarse(
        &self,
        band: &[Sig],
        (from, to): (i64, i64),
        step: i64,
        align: i64,
    ) -> Vec<i64> {
        let n = band.len() as i64;
        // Prefix sums of the coarse profiles: the band, and the segment rows in reach.
        let prefix = |sigs: &mut dyn Iterator<Item = &Sig>| {
            let mut out = vec![[0f64; COARSE]];
            for s in sigs {
                let c = s.coarse();
                let last = *out.last().expect("starts with a zero row");
                out.push(std::array::from_fn(|k| last[k] + c[k] as f64));
            }
            out
        };
        let bp = prefix(&mut band.iter());
        let r0 = (from.max(self.top - n).max(self.top) - self.top) as usize;
        let r1 = ((to + n).min(self.bottom()) - self.top).max(0) as usize;
        let sp = prefix(&mut self.sigs.range(r0.min(r1)..r1));
        let seg_at = |coord: i64| (coord - self.top) as usize - r0;

        let first = from + (align - from).rem_euclid(step);
        let mut scored: Vec<(i64, f64)> = Vec::new();
        let mut d = first;
        while d <= to {
            let (lo, hi) = self.overlap(n, d);
            let blocks = (hi - lo) / step;
            if hi - lo >= MIN_OVERLAP as i64 && blocks >= 3 {
                let mut total = 0.0;
                let mut used = 0;
                for k in 0..COARSE {
                    let (mut sx, mut sy, mut sxx, mut syy, mut sxy) = (0.0, 0.0, 0.0, 0.0, 0.0);
                    for j in 0..blocks {
                        let i = (lo + j * step) as usize;
                        let x = bp[i + step as usize][k] - bp[i][k];
                        let r = seg_at(d + i as i64);
                        let y = sp[r + step as usize][k] - sp[r][k];
                        sx += x;
                        sy += y;
                        sxx += x * x;
                        syy += y * y;
                        sxy += x * y;
                    }
                    let m = blocks as f64;
                    let vx = sxx - sx * sx / m;
                    let vy = syy - sy * sy / m;
                    // Less than about half a grey level of variation: nothing to correlate.
                    let floor = 0.25 * m * (step * step) as f64;
                    if vx > floor && vy > floor {
                        total += (sxy - sx * sy / m) / (vx * vy).sqrt();
                        used += 1;
                    }
                }
                if used > 0 {
                    scored.push((d, total / used as f64));
                }
            }
            d += step;
        }
        let mut peaks: Vec<(i64, f64)> = scored
            .iter()
            .enumerate()
            .filter(|&(i, &(_, v))| {
                v > 0.0
                    && (i == 0 || scored[i - 1].1 <= v)
                    && scored.get(i + 1).is_none_or(|next| next.1 <= v)
            })
            .map(|(_, &p)| p)
            .collect();
        peaks.sort_by(|a, b| b.1.total_cmp(&a.1).then(a.0.cmp(&b.0)));
        peaks.truncate(CANDIDATES);
        peaks.into_iter().map(|(d, _)| d).collect()
    }

    /// Shifts at which a band of `n` rows shares at least [`MIN_OVERLAP`] rows with this
    /// segment.
    pub(crate) fn valid(&self, n: i64) -> Option<(i64, i64)> {
        let valid = (
            self.top - n + MIN_OVERLAP as i64,
            self.bottom() - MIN_OVERLAP as i64,
        );
        (valid.0 <= valid.1).then_some(valid)
    }

    /// The profiles of `band` and this segment that line up when `band`'s row 0 sits at
    /// page coordinate `d`, leaving out rows that are blank in both.
    fn lined_up<'a>(&'a self, band: &'a [Sig], d: i64) -> impl Iterator<Item = (&'a Sig, &'a Sig)> {
        let (lo, hi) = self.overlap(band.len() as i64, d);
        (lo..hi)
            .map(move |i| (&band[i as usize], &self.sigs[(d + i - self.top) as usize]))
            .filter(|(a, b)| !(a.flat && b.flat))
    }

    /// Rows of `band` at `d` that have detail on this segment or in the band.
    pub(crate) fn detail(&self, band: &[Sig], d: i64) -> usize {
        self.lined_up(band, d).count()
    }

    /// The best place in `range` scoring at most `rules.accept`, with no other place within
    /// `best × rules.near + rules.near_abs`. `hint` (the last position) wins a tie, and settles which
    /// of several close places it is (repeated content), as long as that place itself
    /// scores at most `accept`.
    pub(crate) fn search(
        &self,
        band: &[Sig],
        range: (i64, i64),
        hint: Option<i64>,
        rules: Rules,
    ) -> Option<i64> {
        let Rules {
            accept,
            near,
            near_abs,
        } = rules;
        let step = band.len().div_ceil(BLOCKS).max(1) as i64;
        let mut candidates = self.coarse(band, range, step, hint.unwrap_or(range.0));
        if let Some(h) = hint
            && (range.0..=range.1).contains(&h)
            && !candidates.contains(&h)
        {
            candidates.push(h);
        }
        let mut buf = Vec::new();
        let mut fits: Vec<(i64, f32)> = Vec::new();
        for c in candidates {
            // The coarse search only saw every `step`th shift.
            let around = (c - step + 1).max(range.0)..=(c + step - 1).min(range.1);
            let best = around
                .filter_map(|d| Some((d, self.score(band, d, &mut buf)?)))
                .min_by(|a, b| a.1.total_cmp(&b.1).then(a.0.cmp(&b.0)));
            if let Some(f) = best
                && !fits.iter().any(|g| g.0 == f.0)
            {
                fits.push(f);
            }
        }
        let near_hint = |d: i64| hint.is_some_and(|h| (d - h).abs() <= PEAK);
        let best = fits.iter().copied().min_by(|a, b| {
            a.1.total_cmp(&b.1)
                .then(near_hint(b.0).cmp(&near_hint(a.0)))
        })?;
        if best.1 > accept {
            return None;
        }
        let close = |f: &(i64, f32)| f.1 <= best.1 * near + near_abs;
        let rivals = fits.iter().any(|f| (f.0 - best.0).abs() > PEAK && close(f));
        if !rivals {
            return Some(best.0);
        }
        // Several places fit (repeated content): only the last position settles it.
        fits.iter()
            .filter(|f| near_hint(f.0) && close(f) && f.1 <= accept)
            .min_by(|a, b| a.1.total_cmp(&b.1))
            .map(|f| f.0)
    }
}
