// genicon draws the app icon at every size Windows asks for and writes PNGs
// plus a go-winres config. Run: go run ./tools/genicon
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strconv"

	"golang.org/x/image/vector"
)

const k = 0.5523 // cubic Bézier constant for quarter circles

func rrect(r *vector.Rasterizer, x0, y0, x1, y1, rad float32) {
	r.MoveTo(x0+rad, y0)
	r.LineTo(x1-rad, y0)
	r.CubeTo(x1-rad+rad*k, y0, x1, y0+rad-rad*k, x1, y0+rad)
	r.LineTo(x1, y1-rad)
	r.CubeTo(x1, y1-rad+rad*k, x1-rad+rad*k, y1, x1-rad, y1)
	r.LineTo(x0+rad, y1)
	r.CubeTo(x0+rad-rad*k, y1, x0, y1-rad+rad*k, x0, y1-rad)
	r.LineTo(x0, y0+rad)
	r.CubeTo(x0, y0+rad-rad*k, x0+rad-rad*k, y0, x0+rad, y0)
	r.ClosePath()
}

func fill(dst *image.NRGBA, c color.NRGBA, path func(r *vector.Rasterizer)) {
	b := dst.Bounds()
	r := vector.NewRasterizer(b.Dx(), b.Dy())
	path(r)
	r.Draw(dst, b, image.NewUniform(c), image.Point{})
}

func hex(v uint32) color.NRGBA {
	return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
}

// icon draws on a 0..1 design grid scaled to n pixels.
func icon(n int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	s := float32(n)
	small := n <= 24

	// tile: dark rounded square with a faint lighter rim
	fill(img, hex(0x2A2C3A), func(r *vector.Rasterizer) { rrect(r, 0, 0, s, s, s*0.225) })
	inset := s * 0.03
	if small {
		inset = 1
	}
	fill(img, hex(0x14151C), func(r *vector.Rasterizer) {
		rrect(r, inset, inset, s-inset, s-inset, s*0.225-inset)
	})

	// speech bubble in the app accent, tail at bottom-left
	bx0, by0, bx1, by1 := s*0.21, s*0.25, s*0.79, s*0.66
	if small {
		bx0, by0, bx1, by1 = s*0.17, s*0.21, s*0.83, s*0.67
	}
	accent := hex(0x7B82E6)
	fill(img, accent, func(r *vector.Rasterizer) { rrect(r, bx0, by0, bx1, by1, (by1-by0)*0.34) })
	// tail drawn on its own: overlapping paths in one rasterizer cancel out
	fill(img, accent, func(r *vector.Rasterizer) {
		r.MoveTo(bx0+s*0.09, by1-s*0.06)
		r.LineTo(bx0+s*0.27, by1-s*0.06)
		r.QuadTo(bx0+s*0.17, by1+s*0.06, bx0+s*0.06, by1+s*0.13)
		r.QuadTo(bx0+s*0.11, by1+s*0.04, bx0+s*0.09, by1-s*0.06)
		r.ClosePath()
	})

	// two text lines inside the bubble
	ink := hex(0x14151C)
	lh := s * 0.06
	if small {
		lh = max(s*0.09, 1.6)
	}
	lx := bx0 + (bx1-bx0)*0.2
	ly1 := by0 + (by1-by0)*0.34
	ly2 := by0 + (by1-by0)*0.62
	fill(img, ink, func(r *vector.Rasterizer) {
		rrect(r, lx, ly1-lh/2, bx1-(bx1-bx0)*0.2, ly1+lh/2, lh/2)
		rrect(r, lx, ly2-lh/2, bx1-(bx1-bx0)*0.42, ly2+lh/2, lh/2)
	})
	return img
}

func main() {
	out := filepath.Join("assets", "icon")
	os.MkdirAll(out, 0o755)
	sizes := []int{16, 20, 24, 32, 40, 48, 64, 128, 256}
	var pngs [][]byte
	for _, n := range sizes {
		img := icon(n)
		bg := image.NewNRGBA(img.Bounds())
		draw.Draw(bg, bg.Bounds(), img, image.Point{}, draw.Src)
		var buf bytes.Buffer
		if err := png.Encode(&buf, bg); err != nil {
			panic(err)
		}
		os.WriteFile(filepath.Join(out, "icon-"+strconv.Itoa(n)+".png"), buf.Bytes(), 0o644)
		pngs = append(pngs, buf.Bytes())
	}
	os.WriteFile(filepath.Join(out, "wa-lite.ico"), ico(sizes, pngs), 0o644)
}

// ico packs PNG images into a .ico file (supported since Windows Vista).
func ico(sizes []int, pngs [][]byte) []byte {
	var b bytes.Buffer
	le := binary.LittleEndian
	binary.Write(&b, le, [3]uint16{0, 1, uint16(len(pngs))})
	off := 6 + 16*len(pngs)
	for i, p := range pngs {
		d := byte(sizes[i] % 256) // 256 is written as 0
		b.Write([]byte{d, d, 0, 0})
		binary.Write(&b, le, [2]uint16{1, 32})
		binary.Write(&b, le, [2]uint32{uint32(len(p)), uint32(off)})
		off += len(p)
	}
	for _, p := range pngs {
		b.Write(p)
	}
	return b.Bytes()
}
