//! Annotation engine shared by the capture tool (02) and the image editor (03): a port of
//! `docs/01-design/annotate.js`. Pure data and logic, no Qt.
//!
//! Shapes live in the base image's device-pixel space. The crate decides *what* to draw
//! through the [`Painter`] trait; the app's `QtPainter` decides *how* (architecture §04).

pub mod annotator;
pub mod colour;
pub mod geom;
pub mod painter;
pub mod path;
pub mod shape;
pub mod tool;

pub use annotator::{Annotator, DrawOptions, STROKE_SIZES, Style, TextDraft};
pub use colour::Rgba;
pub use geom::{Pt, RectF};
pub use painter::{Align, ApproxMeasure, Cap, DisplayList, Op, Painter, Pen, TextMeasure, TextRun};
pub use path::{El, Path};
pub use shape::{Handle, Shape, ShapeKind};
pub use tool::Tool;
