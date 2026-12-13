//! Row profiles: what rows are compared by, and the thresholds of one capture.

use super::*;

/// A row's profile: luminance averages across its width.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct Sig {
    pub(crate) bands: [u8; BANDS],
    /// No detail: blank margin, a rule of one colour.
    pub(crate) flat: bool,
}

impl Sig {
    /// Mean luminance difference per band.
    pub(crate) fn dist(&self, other: &Sig) -> f32 {
        band_dist(&self.bands, &other.bands)
    }

    pub(crate) fn coarse(&self) -> [f32; COARSE] {
        let per = BANDS / COARSE;
        std::array::from_fn(|c| {
            self.bands[c * per..(c + 1) * per]
                .iter()
                .map(|&v| v as f32)
                .sum::<f32>()
                / per as f32
        })
    }
}

pub(crate) fn band_dist(a: &[u8], b: &[u8]) -> f32 {
    let sum: u32 = a.iter().zip(b).map(|(a, b)| a.abs_diff(*b) as u32).sum();
    sum as f32 / a.len().max(1) as f32
}

/// The mean of `d` leaving out the worst [`TRIM`] (a caret, a hover highlight); `None`
/// with fewer than [`MIN_HITS`] values to say anything.
pub(crate) fn trimmed_mean(d: &mut [f32]) -> Option<f32> {
    if d.len() < MIN_HITS {
        return None;
    }
    let keep = ((d.len() as f32 * (1.0 - TRIM)).ceil() as usize).clamp(MIN_HITS, d.len());
    if keep < d.len() {
        d.select_nth_unstable_by(keep - 1, f32::total_cmp);
    }
    Some(d[..keep].iter().sum::<f32>() / keep as f32)
}

/// Pixels of a row that go into its profile: all but the right edge (scroll bars).
pub(crate) fn profiled(width: u32) -> usize {
    (width - EDGE.min(width / 8)) as usize
}

/// Rows `rows` of `frame` as profiles, ignoring the right edge and the alpha / padding
/// byte.
pub(crate) fn signatures(frame: &VideoFrame, rows: std::ops::Range<usize>) -> Vec<Sig> {
    let w = frame.size.width as usize;
    let used = profiled(frame.size.width);
    let rgb = frame.format.rgb_offsets();
    frame
        .data
        .chunks_exact((w * 4).max(4))
        .take(rows.end)
        .skip(rows.start)
        .map(|row| {
            let (bands, flat) = profile::<BANDS>(&row[..used * 4], rgb);
            Sig { bands, flat }
        })
        .collect()
}

/// Every other column is enough for band averages, and halves the cost.
pub(crate) const SAMPLE: usize = 2;

/// `N` luminance averages across `row`, and whether it has no detail.
pub(crate) fn profile<const N: usize>(row: &[u8], [ri, gi, bi]: [usize; 3]) -> ([u8; N], bool) {
    let px = row.as_chunks::<4>().0;
    let n = px.len();
    let mut bands = [0u8; N];
    if n == 0 {
        return (bands, true);
    }
    let (mut lo, mut hi) = (u8::MAX, 0u8);
    for (k, out) in bands.iter_mut().enumerate() {
        let from = (k * n / N).min(n - 1);
        let to = ((k + 1) * n / N).clamp(from + 1, n);
        let (mut sum, mut count) = (0u32, 0u32);
        for p in px[from..to].iter().step_by(SAMPLE) {
            let l = ((p[ri] as u32 * 77 + p[gi] as u32 * 150 + p[bi] as u32 * 29) >> 8) as u8;
            lo = lo.min(l);
            hi = hi.max(l);
            sum += l as u32;
            count += 1;
        }
        *out = (sum / count.max(1)) as u8;
    }
    (bands, hi - lo <= FLAT_RANGE)
}

/// The thresholds of one capture. Distances between rows scale with the page's contrast:
/// on dim text on a dark background unrelated lines are only a grey level or two apart,
/// and the constants above would call them the same row. So each threshold shrinks with
/// the measured contrast, but not below a multiple of the measured noise, or noise alone
/// would look like movement. It never grows past its constant: on a stream so noisy that
/// the floor would, the thresholds stay as they are for ordinary pages.
#[derive(Debug, Clone, Copy)]
pub(crate) struct Tune {
    pub(crate) same: f32,
    pub(crate) accept: f32,
    pub(crate) strict: f32,
    pub(crate) near_abs: f32,
    pub(crate) fine: f32,
}

impl Tune {
    /// From the first frame's profiles. Contrast is the median distance between rows a
    /// third of the frame apart; noise is the jitter between neighbouring bands of blank
    /// rows, which is what two frames of the same row differ by.
    pub(crate) fn measure(sigs: &[Sig]) -> Self {
        let h = sigs.len();
        let k = h / 3;
        let mut d: Vec<f32> = (0..h.saturating_sub(k))
            .filter(|&i| k > 0 && !(sigs[i].flat && sigs[i + k].flat))
            .map(|i| sigs[i].dist(&sigs[i + k]))
            .collect();
        let contrast = if d.len() < MIN_OVERLAP as usize {
            CONTRAST_REF
        } else {
            let mid = d.len() / 2;
            *d.select_nth_unstable_by(mid, f32::total_cmp).1
        };
        let blank: Vec<f32> = sigs
            .iter()
            .filter(|s| s.flat)
            .map(|s| band_dist(&s.bands[..BANDS - 1], &s.bands[1..]))
            .collect();
        let noise = if blank.len() < 8 {
            NOISE_DEFAULT
        } else {
            blank.iter().sum::<f32>() / blank.len() as f32
        };
        Self::new(contrast, noise)
    }

    pub(crate) fn new(contrast: f32, noise: f32) -> Self {
        let scale = (contrast / CONTRAST_REF).clamp(0.0, 1.0);
        let at = |base: f32, floor: f32| (base * scale).max(floor * noise).min(base);
        Self {
            same: at(SAME, 2.5),
            accept: at(ACCEPT, 4.0),
            strict: at(STRICT_ACCEPT, 3.0),
            near_abs: at(NEAR_ABS, 1.0),
            fine: at(FINE_ACCEPT, 4.0),
        }
    }
}

/// What a search accepts: the best place must score at most `accept`, and no other place
/// may come within `best × near + near_abs`.
#[derive(Debug, Clone, Copy)]
pub(crate) struct Rules {
    pub(crate) accept: f32,
    pub(crate) near: f32,
    pub(crate) near_abs: f32,
}

impl Tune {
    /// Near the last position, where the page is expected.
    pub(crate) fn near(&self) -> Rules {
        Rules {
            accept: self.accept,
            near: NEAR,
            near_abs: self.near_abs,
        }
    }

    /// Anywhere on a part: more likely chance than the page, so stricter.
    pub(crate) fn far(&self) -> Rules {
        Rules {
            accept: self.strict,
            near: STRICT_NEAR,
            near_abs: self.near_abs,
        }
    }
}

/// Row `y` of `frame` as RGBA.
pub(crate) fn rgba_row(frame: &VideoFrame, y: usize) -> Box<[u8]> {
    let w = frame.size.width as usize * 4;
    frame.data[y * w..(y + 1) * w]
        .as_chunks::<4>()
        .0
        .iter()
        .flat_map(|p| {
            let [r, g, b] = frame.format.rgb(p);
            [r, g, b, 255]
        })
        .collect()
}
