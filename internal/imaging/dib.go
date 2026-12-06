package imaging

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
)

// DIBToImage decodes an uncompressed 24/32-bit device-independent bitmap (CF_DIB),
// which is what screenshots and most apps put on the clipboard.
func DIBToImage(b []byte) image.Image {
	if len(b) < 40 {
		return nil
	}
	le := binary.LittleEndian
	hdr := int(le.Uint32(b[0:]))
	w := int(int32(le.Uint32(b[4:])))
	h := int(int32(le.Uint32(b[8:])))
	bpp := int(le.Uint16(b[14:]))
	comp := le.Uint32(b[16:])
	if w <= 0 || h == 0 || (bpp != 24 && bpp != 32) || (comp != 0 && comp != 3) {
		return nil
	}
	off := hdr
	if comp == 3 && hdr == 40 {
		off += 12 // colour masks follow a plain BITMAPINFOHEADER
	}
	topDown := h < 0
	if topDown {
		h = -h
	}
	stride := (w*bpp/8 + 3) &^ 3
	if len(b) < off+stride*h {
		return nil
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	px := b[off:]
	allZeroAlpha := true
	for y := 0; y < h; y++ {
		sy := h - 1 - y
		if topDown {
			sy = y
		}
		row := px[sy*stride:]
		for x := 0; x < w; x++ {
			i := y*img.Stride + x*4
			if bpp == 24 {
				img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = row[x*3+2], row[x*3+1], row[x*3], 255
			} else {
				img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = row[x*4+2], row[x*4+1], row[x*4], row[x*4+3]
				if row[x*4+3] != 0 {
					allZeroAlpha = false
				}
			}
		}
	}
	if bpp == 32 && allZeroAlpha { // many apps leave alpha unset
		for i := 3; i < len(img.Pix); i += 4 {
			img.Pix[i] = 255
		}
	}
	return img
}

func EncodePNG(img image.Image) []byte {
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}
