package ui

import (
	"image"
	"unsafe"

	qt "github.com/mappu/miqt/qt6"
)

// QImage copies src into a new QImage. image.RGBA is premultiplied RGBA,
// which matches Qt's RGBA8888_Premultiplied byte for byte. Go's garbage
// collector frees it.
func QImage(src *image.RGBA) *qt.QImage {
	img := newQImage(src)
	img.GoGC()
	return img
}

// newQImage is QImage for callers that delete the result themselves.
func newQImage(src *image.RGBA) *qt.QImage {
	b := src.Bounds()
	img := qt.NewQImage3(b.Dx(), b.Dy(), qt.QImage__Format_RGBA8888_Premultiplied)
	if b.Empty() {
		return img
	}
	dst := unsafe.Slice(img.Bits(), img.SizeInBytes())
	stride := int(img.BytesPerLine())
	row := b.Dx() * 4
	for y := range b.Dy() {
		off := src.PixOffset(b.Min.X, b.Min.Y+y)
		copy(dst[y*stride:y*stride+row], src.Pix[off:off+row])
	}
	return img
}

// Pixmap converts src to a QPixmap for drawing on screen: the screen's
// native format, so drawing it needs no conversion. It must be called on
// the main thread. Go's garbage collector frees it.
func Pixmap(src *image.RGBA) *qt.QPixmap {
	img := newQImage(src)
	defer img.Delete()
	// miqt frees returned values with a finalizer.
	return qt.QPixmap_FromImage(img)
}

// ImageOf copies a QImage into a new image.RGBA.
func ImageOf(img *qt.QImage) *image.RGBA {
	conv := img.ConvertToFormat(qt.QImage__Format_RGBA8888_Premultiplied)
	w, h := conv.Width(), conv.Height()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if w == 0 || h == 0 {
		return out
	}
	src := unsafe.Slice(conv.Bits(), conv.SizeInBytes())
	stride := int(conv.BytesPerLine())
	for y := range h {
		copy(out.Pix[y*out.Stride:y*out.Stride+w*4], src[y*stride:])
	}
	return out
}
