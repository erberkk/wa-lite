// Package imaging decodes and resizes images for display: WebP (incl. the first
// frame of animated stickers), clipboard bitmaps, and high-quality downscaling.
package imaging

import (
	"image"
	_ "image/gif" // register decoders
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Fit returns src scaled to fit within box, never upscaled.
func Fit(src image.Image, box image.Point) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return src
	}
	s := min(float64(box.X)/float64(w), float64(box.Y)/float64(h), 1)
	nw, nh := int(float64(w)*s+0.5), int(float64(h)*s+0.5)
	if nw == w && nh == h {
		return src
	}
	dst := image.NewRGBA(image.Rect(0, 0, max(nw, 1), max(nh, 1)))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	return dst
}

// Cover scales and center-crops src to exactly size.
func Cover(src image.Image, size image.Point) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return src
	}
	s := max(float64(size.X)/float64(w), float64(size.Y)/float64(h))
	cw, ch := int(float64(size.X)/s), int(float64(size.Y)/s)
	x0, y0 := b.Min.X+(w-cw)/2, b.Min.Y+(h-ch)/2
	dst := image.NewRGBA(image.Rectangle{Max: size})
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, image.Rect(x0, y0, x0+cw, y0+ch), draw.Src, nil)
	return dst
}

// DecodeFile decodes any supported image file.
func DecodeFile(path string) (image.Image, error) {
	if strings.EqualFold(filepath.Ext(path), ".webp") {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return DecodeWebP(b)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	return img, err
}
