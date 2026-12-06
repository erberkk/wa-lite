package ui

import (
	"image/color"
	"time"

	"gioui.org/op"
	"gioui.org/widget"
)

// fadeState is one eased 0..1 value, e.g. how "hovered" a button is.
type fadeState struct {
	v  float32
	at time.Time
}

var fades = map[any]*fadeState{}

const fadeDur = 130 * time.Millisecond

// fade eases the value for key toward 1 (on) or 0 (off) and asks for another
// frame only while it is still moving, so an idle window stays at 0% CPU.
func fade(gtx C, key any, on bool) float32 { return fadeFor(gtx, key, on, fadeDur) }

// fadeFor is fade with its own duration.
func fadeFor(gtx C, key any, on bool, dur time.Duration) float32 {
	st := fades[key]
	if st == nil { // a new value starts where it is meant to be, not animating
		st = &fadeState{at: gtx.Now}
		if on {
			st.v = 1
		}
		fades[key] = st
	}
	dt := gtx.Now.Sub(st.at)
	st.at = gtx.Now
	if dt > 50*time.Millisecond { // first frame after a pause: don't jump
		dt = 16 * time.Millisecond
	}
	step := float32(dt) / float32(dur)
	target := float32(0)
	if on {
		target = 1
	}
	switch {
	case st.v < target:
		st.v = min(st.v+step, target)
	case st.v > target:
		st.v = max(st.v-step, target)
	}
	if st.v != target {
		gtx.Execute(op.InvalidateCmd{})
	}
	t := st.v
	return t * t * (3 - 2*t) // smoothstep
}

// mix blends from→to by t. A transparent start keeps the target's colour so the
// fade does not pass through a muddy tint.
func mix(from, to color.NRGBA, t float32) color.NRGBA {
	if from.A == 0 {
		from = to
		from.A = 0
	}
	l := func(a, b uint8) uint8 { return uint8(float32(a) + (float32(b)-float32(a))*t + 0.5) }
	return color.NRGBA{l(from.R, to.R), l(from.G, to.G), l(from.B, to.B), l(from.A, to.A)}
}

// hoverBg is the background of a clickable: base at rest, hover while the
// pointer is over it, press while held, each eased in and out.
func hoverBg(gtx C, cl *widget.Clickable, base, hover, press color.NRGBA) color.NRGBA {
	h := fade(gtx, cl, cl.Hovered())
	bg := mix(base, hover, h)
	if p := fade(gtx, [2]any{cl, 1}, cl.Pressed()); p > 0 {
		bg = mix(bg, press, p)
	}
	return bg
}

var lastPrune time.Time

// pruneFades forgets values that are at rest and unused for a while (rows of
// chats that were closed), so the map does not grow for the whole session.
func pruneFades(now time.Time) {
	if now.Sub(lastPrune) < 10*time.Second {
		return
	}
	lastPrune = now
	for k, st := range fades {
		if (st.v == 0 || st.v == 1) && now.Sub(st.at) > 10*time.Second {
			delete(fades, k)
		}
	}
}
