package ui

import (
	"image"
	"image/color"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"wa-lite/internal/store"
)

// withQuote puts the quoted message above body when m is a reply. The quote
// is stretched to the width of the bubble, so the two line up.
func (u *UI) withQuote(m store.Msg, body layout.Widget) layout.Widget {
	if m.ReplyID == "" {
		return body
	}
	return func(gtx C) D {
		gtx.Constraints.Min = image.Point{}
		q := u.quote(m)
		rec := op.Record(gtx.Ops)
		qd := q(gtx, 0)
		rec.Stop()
		rec = op.Record(gtx.Ops)
		bd := body(gtx)
		bc := rec.Stop()
		w := max(qd.Size.X, bd.Size.X)
		rec = op.Record(gtx.Ops)
		qd = q(gtx, w)
		qc := rec.Stop()
		qc.Add(gtx.Ops)
		gap := gtx.Dp(7)
		t := op.Offset(image.Pt(0, qd.Size.Y+gap)).Push(gtx.Ops)
		bc.Add(gtx.Ops)
		t.Pop()
		return D{Size: image.Pt(w, qd.Size.Y+gap+bd.Size.Y)}
	}
}

// quote is the block showing which message a reply answers: a stripe and a
// faint wash in the author's colour, their name, and up to two lines of the
// text, cut with an ellipsis. Clicking it jumps to that message.
func (u *UI) quote(m store.Msg) func(gtx C, width int) D {
	return func(gtx C, width int) D {
		name := m.ReplyName
		if name == "" {
			name = "Mesaj"
		}
		col := hueFor(m.ReplyTo)
		cl := u.quoteBt.get(m.Key())
		if cl.Clicked(gtx) {
			u.jump, u.jumpTries = m.ReplyID, 0
			gtx.Execute(op.InvalidateCmd{}) // scroll on the very next frame
		}
		bg := rgba(0x000000, 0x66) // darker than the bubble, like WhatsApp's own quote
		bg = hoverBg(gtx, cl, bg, rgba(0x000000, 0x88), rgba(0x000000, 0xA0))
		if width > 0 {
			gtx.Constraints.Min.X, gtx.Constraints.Max.X = width, width
		}
		return cl.Layout(gtx, func(gtx C) D {
			return withBg(gtx, bg, 8, func(gtx C) D {
				return layout.Stack{}.Layout(gtx,
					layout.Expanded(func(gtx C) D { return quoteBar(gtx, col) }),
					layout.Stacked(func(gtx C) D {
						if width > 0 {
							gtx.Constraints.Min.X = width
						}
						return layout.Inset{Left: 13, Right: 12, Top: 6, Bottom: 7}.Layout(gtx, func(gtx C) D {
							txt := u.label(12, oneLine(m.ReplyText), colSoft, font.Normal, 2)
							txt.Truncator = "…"
							return column(gtx, gtx.Dp(1), u.label(11.5, name, lighten(col), font.SemiBold, 1).Layout, txt.Layout)
						})
					}),
				)
			})
		})
	}
}

// lighten brightens a colour so a name stays readable on a dark wash.
func lighten(c color.NRGBA) color.NRGBA {
	f := func(v uint8) uint8 { return uint8(int(v) + (255-int(v))*35/100) }
	return color.NRGBA{R: f(c.R), G: f(c.G), B: f(c.B), A: 0xff}
}

// quoteBar is the coloured stripe at the left edge of a quote.
func quoteBar(gtx C, col color.NRGBA) D {
	sz := image.Pt(gtx.Dp(3), gtx.Constraints.Min.Y)
	defer clip.RRect{Rect: image.Rectangle{Max: sz}, NW: gtx.Dp(3), SW: gtx.Dp(3), NE: gtx.Dp(1), SE: gtx.Dp(1)}.Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, col)
	return D{Size: sz}
}

// swipeHint is the reply arrow that appears behind a bubble being dragged.
func (u *UI) swipeHint(gtx C, dx float32, h int) {
	prog := min(dx/float32(gtx.Dp(swipeTrigger)), 1)
	col := colMuted
	if prog >= 1 {
		col = colAccent
	}
	col.A = uint8(float32(col.A) * (0.25 + 0.75*prog))
	size := unit.Dp(18)
	px := gtx.Dp(size)
	t := offset(gtx, image.Pt(int(dx/2)-px/2, h/2-px/2))
	strokeIcon(gtx, size, col, icReply)
	t()
}

// quoteW is the quote at its natural width, for bubbles that size themselves.
func (u *UI) quoteW(m store.Msg) layout.Widget {
	q := u.quote(m)
	return func(gtx C) D { return q(gtx, 0) }
}
