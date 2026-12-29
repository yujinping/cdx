package ui

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"sync/atomic"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui/imagepreview"
)

// imageViewer holds the single image-preview dialog. The Preview pointer is
// kept for the lifetime of the model: imagepreview remembers zoom and pan in
// it and must not be copied between frames.
type imageViewer struct {
	preview *imagepreview.Preview
	bitmap  gfx.Bitmap
	title   string
}

var nextPreviewBitmapID atomic.Uint64

// openImagePreview decodes PNG/JPEG/GIF bytes and opens the preview. Nothing
// in the viewer changes unless decoding succeeds.
func (m *Model) openImagePreview(title string, data []byte) error {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("decode image: %w", err)
	}
	if m.viewer.preview == nil {
		m.viewer.preview = imagepreview.New()
	}
	m.viewer.bitmap = bitmapFromImage(img)
	m.viewer.title = title
	m.viewer.preview.Open()
	return nil
}

// bitmapFromImage converts an image to Viva's premultiplied BGRA layout.
// image.Image.RGBA already returns alpha-premultiplied 16-bit channels, so
// shifting each channel to 8 bits gives the representation Viva expects.
func bitmapFromImage(img image.Image) gfx.Bitmap {
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	stride := w * 4
	pix := make([]byte, stride*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b, a := img.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			o := y*stride + x*4
			pix[o+0] = byte(b >> 8)
			pix[o+1] = byte(g >> 8)
			pix[o+2] = byte(r >> 8)
			pix[o+3] = byte(a >> 8)
		}
	}
	return gfx.Bitmap{
		Pix:     pix,
		Width:   w,
		Height:  h,
		Stride:  stride,
		ID:      nextPreviewBitmapID.Add(1),
		Version: 1,
	}
}
