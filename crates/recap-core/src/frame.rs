//! Images: still [`Frame`]s, monitor [`Output`]s, the [`FrozenDesktop`], and the
//! [`VideoFrame`]s a screencast delivers for recording.

use std::sync::Arc;

use crate::geometry::{PxPoint, PxRect, PxSize, Scale};

/// An RGBA8 image, straight (non-premultiplied) alpha, rows packed with no padding.
///
/// Pixel data is shared (`Arc<[u8]>`), so cloning a frame and sending it to another
/// thread is cheap (architecture §06).
#[derive(Clone, PartialEq, Eq)]
pub struct Frame {
    size: PxSize,
    data: Arc<[u8]>,
}

impl std::fmt::Debug for Frame {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("Frame")
            .field("size", &self.size)
            .finish_non_exhaustive()
    }
}

#[derive(Debug, thiserror::Error)]
#[error("frame data is {actual} bytes, expected {expected} for {width}×{height} RGBA")]
pub struct FrameSizeMismatch {
    pub width: u32,
    pub height: u32,
    pub expected: usize,
    pub actual: usize,
}

impl Frame {
    pub const BYTES_PER_PIXEL: usize = 4;

    pub fn new(size: PxSize, data: impl Into<Arc<[u8]>>) -> Result<Self, FrameSizeMismatch> {
        let data = data.into();
        let expected = size.width as usize * size.height as usize * Self::BYTES_PER_PIXEL;
        if data.len() != expected {
            return Err(FrameSizeMismatch {
                width: size.width,
                height: size.height,
                expected,
                actual: data.len(),
            });
        }
        Ok(Self { size, data })
    }

    pub fn filled(size: PxSize, rgba: [u8; 4]) -> Self {
        let n = size.width as usize * size.height as usize;
        let data: Vec<u8> = rgba.iter().copied().cycle().take(n * 4).collect();
        Self {
            size,
            data: data.into(),
        }
    }

    pub fn size(&self) -> PxSize {
        self.size
    }

    pub fn width(&self) -> u32 {
        self.size.width
    }

    pub fn height(&self) -> u32 {
        self.size.height
    }

    pub fn data(&self) -> &[u8] {
        &self.data
    }

    pub fn stride(&self) -> usize {
        self.size.width as usize * Self::BYTES_PER_PIXEL
    }

    /// The RGBA value at `p`, or `None` outside the frame.
    pub fn pixel(&self, p: PxPoint) -> Option<[u8; 4]> {
        if p.x < 0 || p.y < 0 || p.x as u32 >= self.size.width || p.y as u32 >= self.size.height {
            return None;
        }
        let i = p.y as usize * self.stride() + p.x as usize * 4;
        Some([
            self.data[i],
            self.data[i + 1],
            self.data[i + 2],
            self.data[i + 3],
        ])
    }

    /// Copy out a region (clipped to the frame). Returns `None` if nothing is left.
    pub fn crop(&self, region: PxRect) -> Option<Frame> {
        let bounds = PxRect::new(0, 0, self.size.width, self.size.height);
        let r = region.intersect(&bounds)?;
        let row_bytes = r.width as usize * 4;
        let mut out = Vec::with_capacity(row_bytes * r.height as usize);
        for y in r.y..r.bottom() {
            let start = y as usize * self.stride() + r.x as usize * 4;
            out.extend_from_slice(&self.data[start..start + row_bytes]);
        }
        Some(Frame {
            size: r.size(),
            data: out.into(),
        })
    }

    /// A copy scaled down to fit inside `max`, keeping the aspect ratio (Quick access and
    /// History thumbnails). Each output pixel averages the source pixels it covers. Frames
    /// that already fit are returned as is (cheap: the pixels are shared).
    pub fn thumbnail(&self, max: PxSize) -> Frame {
        let (w, h) = (self.size.width, self.size.height);
        let fit = self.size.fit_within(max);
        if fit == self.size {
            return self.clone();
        }
        let (tw, th) = (fit.width, fit.height);
        let mut out = Vec::with_capacity(tw as usize * th as usize * 4);
        let stride = self.stride();
        for ty in 0..th {
            let y0 = (ty as u64 * h as u64 / th as u64) as usize;
            let y1 = (((ty + 1) as u64 * h as u64 / th as u64) as usize).max(y0 + 1);
            for tx in 0..tw {
                let x0 = (tx as u64 * w as u64 / tw as u64) as usize;
                let x1 = (((tx + 1) as u64 * w as u64 / tw as u64) as usize).max(x0 + 1);
                let mut sum = [0u64; 4];
                for y in y0..y1 {
                    let row = &self.data[y * stride + x0 * 4..y * stride + x1 * 4];
                    for px in row.as_chunks::<4>().0 {
                        for (s, v) in sum.iter_mut().zip(px) {
                            *s += *v as u64;
                        }
                    }
                }
                let n = ((y1 - y0) * (x1 - x0)) as u64;
                out.extend(sum.map(|s| ((s + n / 2) / n) as u8));
            }
        }
        Frame {
            size: PxSize::new(tw, th),
            data: out.into(),
        }
    }
}

#[derive(Debug, thiserror::Error)]
pub enum PngError {
    #[error("could not decode PNG: {0}")]
    Decode(#[from] png::DecodingError),
    #[error("could not encode PNG: {0}")]
    Encode(#[from] png::EncodingError),
    #[error("unsupported PNG layout: {0}")]
    Unsupported(String),
}

impl Frame {
    /// Encode as an 8-bit RGBA PNG. Screenshots are opaque, so a fast compression level is
    /// used: saving must not hold up the next capture.
    pub fn to_png(&self) -> Result<Vec<u8>, PngError> {
        let mut out = Vec::new();
        let mut enc = png::Encoder::new(&mut out, self.size.width, self.size.height);
        enc.set_color(png::ColorType::Rgba);
        enc.set_depth(png::BitDepth::Eight);
        enc.set_compression(png::Compression::Fast);
        let mut w = enc.write_header()?;
        w.write_image_data(&self.data)?;
        w.finish()?;
        Ok(out)
    }

    /// Decode any 8- or 16-bit PNG (grey, grey+alpha, RGB, RGBA, palette) into RGBA8.
    pub fn from_png(bytes: &[u8]) -> Result<Frame, PngError> {
        let mut dec = png::Decoder::new(std::io::Cursor::new(bytes));
        dec.set_transformations(png::Transformations::normalize_to_color8());
        let mut reader = dec.read_info()?;
        let buf_len = reader
            .output_buffer_size()
            .ok_or_else(|| PngError::Unsupported("image too large".into()))?;
        let mut buf = vec![0; buf_len];
        let info = reader.next_frame(&mut buf)?;
        buf.truncate(info.buffer_size());
        if info.bit_depth != png::BitDepth::Eight {
            return Err(PngError::Unsupported(format!("{:?} bits", info.bit_depth)));
        }
        let n = info.width as usize * info.height as usize;
        let rgba: Vec<u8> = match info.color_type {
            png::ColorType::Rgba => buf,
            png::ColorType::Rgb => buf
                .as_chunks::<3>()
                .0
                .iter()
                .flat_map(|p| [p[0], p[1], p[2], 255])
                .collect(),
            png::ColorType::GrayscaleAlpha => buf
                .as_chunks::<2>()
                .0
                .iter()
                .flat_map(|p| [p[0], p[0], p[0], p[1]])
                .collect(),
            png::ColorType::Grayscale => buf.iter().flat_map(|&g| [g, g, g, 255]).collect(),
            png::ColorType::Indexed => {
                return Err(PngError::Unsupported("palette was not expanded".into()));
            }
        };
        debug_assert_eq!(rgba.len(), n * 4);
        Frame::new(PxSize::new(info.width, info.height), rgba)
            .map_err(|e| PngError::Unsupported(e.to_string()))
    }
}

/// One monitor.
#[derive(Debug, Clone, PartialEq)]
pub struct Output {
    /// Connector name, e.g. `DP-1`.
    pub name: String,
    /// Position and size in the global desktop, in device pixels.
    pub geometry: PxRect,
    /// Logical ↔ device pixel factor.
    pub scale: Scale,
}

/// One still image per output, all taken at the same instant (architecture §04).
///
/// Shared by the Capture menu (01), the capture tool (02), OCR and colour pick.
#[derive(Debug, Clone)]
pub struct FrozenDesktop {
    pub screens: Vec<FrozenScreen>,
}

#[derive(Debug, Clone)]
pub struct FrozenScreen {
    pub output: Output,
    pub frame: Frame,
}

impl FrozenDesktop {
    /// The screen whose output contains the global point `p`.
    pub fn screen_at(&self, p: PxPoint) -> Option<&FrozenScreen> {
        self.screens.iter().find(|s| s.output.geometry.contains(p))
    }

    pub fn screen(&self, name: &str) -> Option<&FrozenScreen> {
        self.screens.iter().find(|s| s.output.name == name)
    }
}

// ---------------------------------------------------------------------------------------------
// Video frames
// ---------------------------------------------------------------------------------------------

/// Byte order of 4-byte pixels as they come from the compositor.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum PixelFormat {
    Bgrx,
    Bgra,
    Rgbx,
    Rgba,
}

impl PixelFormat {
    /// Byte offsets of red, green and blue within a pixel, for loops that read many pixels.
    pub fn rgb_offsets(self) -> [usize; 3] {
        match self {
            PixelFormat::Bgrx | PixelFormat::Bgra => [2, 1, 0],
            PixelFormat::Rgbx | PixelFormat::Rgba => [0, 1, 2],
        }
    }

    /// `[r, g, b]` of one pixel in this format.
    pub fn rgb(self, px: &[u8]) -> [u8; 3] {
        let [r, g, b] = self.rgb_offsets();
        [px[r], px[g], px[b]]
    }
}

/// One cropped frame: rows packed (`width * 4` bytes each).
#[derive(Debug, Clone)]
pub struct VideoFrame {
    pub size: PxSize,
    pub format: PixelFormat,
    pub data: Vec<u8>,
}

impl VideoFrame {
    /// As RGBA8 (thumbnails).
    pub fn to_rgba(&self) -> Vec<u8> {
        let mut out = Vec::with_capacity(self.data.len());
        for px in self.data.as_chunks::<4>().0 {
            let [r, g, b] = self.format.rgb(px);
            out.extend([r, g, b, 255]);
        }
        out
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn gradient(w: u32, h: u32) -> Frame {
        let mut d = Vec::new();
        for y in 0..h {
            for x in 0..w {
                d.extend_from_slice(&[x as u8, y as u8, 0, 255]);
            }
        }
        Frame::new(PxSize::new(w, h), d).unwrap()
    }

    #[test]
    fn rejects_wrong_length() {
        assert!(Frame::new(PxSize::new(2, 2), vec![0u8; 15]).is_err());
    }

    #[test]
    fn pixel_lookup() {
        let f = gradient(4, 3);
        assert_eq!(f.pixel(PxPoint::new(3, 2)), Some([3, 2, 0, 255]));
        assert_eq!(f.pixel(PxPoint::new(4, 0)), None);
        assert_eq!(f.pixel(PxPoint::new(-1, 0)), None);
    }

    #[test]
    fn crop_clips() {
        let f = gradient(10, 10);
        let c = f.crop(PxRect::new(8, 7, 5, 5)).unwrap();
        assert_eq!(c.size(), PxSize::new(2, 3));
        assert_eq!(c.pixel(PxPoint::new(0, 0)), Some([8, 7, 0, 255]));
        assert_eq!(c.pixel(PxPoint::new(1, 2)), Some([9, 9, 0, 255]));
        assert!(f.crop(PxRect::new(20, 20, 5, 5)).is_none());
    }

    #[test]
    fn png_round_trip() {
        let f = gradient(7, 5);
        let png = f.to_png().unwrap();
        assert_eq!(&png[1..4], b"PNG");
        assert_eq!(Frame::from_png(&png).unwrap(), f);
    }

    #[test]
    fn png_rgb_gets_opaque_alpha() {
        let mut out = Vec::new();
        let mut enc = png::Encoder::new(&mut out, 2, 1);
        enc.set_color(png::ColorType::Rgb);
        let mut w = enc.write_header().unwrap();
        w.write_image_data(&[1, 2, 3, 4, 5, 6]).unwrap();
        w.finish().unwrap();
        let f = Frame::from_png(&out).unwrap();
        assert_eq!(f.data(), &[1, 2, 3, 255, 4, 5, 6, 255]);
    }

    #[test]
    fn frozen_screen_lookup() {
        let mk = |name: &str, x| FrozenScreen {
            output: Output {
                name: name.into(),
                geometry: PxRect::new(x, 0, 100, 100),
                scale: Scale(1.0),
            },
            frame: Frame::filled(PxSize::new(100, 100), [0, 0, 0, 255]),
        };
        let d = FrozenDesktop {
            screens: vec![mk("DP-1", 0), mk("DP-2", 100)],
        };
        assert_eq!(
            d.screen_at(PxPoint::new(150, 10)).unwrap().output.name,
            "DP-2"
        );
        assert!(d.screen_at(PxPoint::new(250, 10)).is_none());
    }

    #[test]
    fn thumbnail_fits_and_averages() {
        // 4×2: left half black, right half white.
        let mut d = Vec::new();
        for _ in 0..2 {
            for x in 0..4 {
                let v = if x < 2 { 0 } else { 255 };
                d.extend([v, v, v, 255]);
            }
        }
        let f = Frame::new(PxSize::new(4, 2), d).unwrap();
        let t = f.thumbnail(PxSize::new(2, 2));
        assert_eq!(t.size(), PxSize::new(2, 1));
        assert_eq!(t.pixel(PxPoint::new(0, 0)), Some([0, 0, 0, 255]));
        assert_eq!(t.pixel(PxPoint::new(1, 0)), Some([255, 255, 255, 255]));
        assert_eq!(f.thumbnail(PxSize::new(10, 10)), f, "small frames are kept");
        let tall =
            Frame::filled(PxSize::new(100, 1000), [1, 2, 3, 4]).thumbnail(PxSize::new(64, 40));
        assert_eq!(tall.size(), PxSize::new(4, 40));
        assert_eq!(tall.pixel(PxPoint::new(3, 39)), Some([1, 2, 3, 4]));
    }
}
