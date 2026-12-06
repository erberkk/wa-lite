package imaging

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"

	"golang.org/x/image/webp"
)

// DecodeWebP decodes static WebP, and for animated WebP (which x/image/webp
// rejects) the first frame, placed on its canvas.
func DecodeWebP(b []byte) (image.Image, error) {
	if img, err := webp.Decode(bytes.NewReader(b)); err == nil {
		return img, nil
	}
	return webpFirstFrame(b)
}

func webpFirstFrame(b []byte) (image.Image, error) {
	if len(b) < 30 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return nil, errors.New("not webp")
	}
	le := binary.LittleEndian
	var canvasW, canvasH int
	for p := 12; p+8 <= len(b); {
		id := string(b[p : p+4])
		n := int(le.Uint32(b[p+4:]))
		body := p + 8
		if body+n > len(b) {
			break
		}
		switch id {
		case "VP8X":
			if n >= 10 {
				canvasW = int(u24(b[body+4:])) + 1
				canvasH = int(u24(b[body+7:])) + 1
			}
		case "ANMF":
			if n < 16 {
				return nil, errors.New("bad frame")
			}
			fx, fy := int(u24(b[body:]))*2, int(u24(b[body+3:]))*2
			fw, fh := int(u24(b[body+6:]))+1, int(u24(b[body+9:]))+1
			frame := b[body+16 : body+n]
			img, err := decodeFrame(frame, fw, fh)
			if err != nil {
				return nil, err
			}
			if canvasW <= 0 || canvasH <= 0 {
				return img, nil
			}
			canvas := image.NewNRGBA(image.Rect(0, 0, canvasW, canvasH))
			draw.Draw(canvas, image.Rect(fx, fy, fx+fw, fy+fh), img, img.Bounds().Min, draw.Over)
			return canvas, nil
		}
		p = body + n + n&1 // chunks are padded to even sizes
	}
	return nil, errors.New("no frame")
}

// decodeFrame wraps one animation frame's chunks (ALPH? + VP8/VP8L) in a
// standalone WebP container and decodes it.
func decodeFrame(chunks []byte, w, h int) (image.Image, error) {
	var buf bytes.Buffer
	hasAlpha := bytes.Contains(chunks[:min(len(chunks), 8)], []byte("ALPH"))
	body := chunks
	if hasAlpha {
		vp8x := make([]byte, 18)
		copy(vp8x, "VP8X")
		binary.LittleEndian.PutUint32(vp8x[4:], 10)
		vp8x[8] = 0x10 // alpha
		put24(vp8x[12:], uint32(w-1))
		put24(vp8x[15:], uint32(h-1))
		body = append(vp8x, chunks...)
	}
	buf.WriteString("RIFF")
	binary.Write(&buf, binary.LittleEndian, uint32(4+len(body)))
	buf.WriteString("WEBP")
	buf.Write(body)
	return webp.Decode(&buf)
}

func u24(b []byte) uint32 { return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 }

func put24(b []byte, v uint32) { b[0], b[1], b[2] = byte(v), byte(v>>8), byte(v>>16) }
