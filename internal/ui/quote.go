package ui

import (
	"image"
	"image/color"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"wa-lite/internal/store"
)

// withQuote puts the quoted message above body when m is a reply.
func (u *UI) withQuote(m store.Msg, body layout.Widget) layout.Widget {
	if m.ReplyID == "" {
		return body
	}
	return func(gtx C) D { return column(gtx, gtx.Dp(6), u.quote(m), body) }
}

// quote is the small block showing which message a reply answers: author in
// their colour and up to two lines of text, cut with an ellipsis.
func (u *UI) quote(m store.Msg) layout.Widget {
	return func(gtx C) D {
		name := m.ReplyName
		if name == "" {
			name = "Mesaj"
		}
		col := hueFor(m.ReplyTo)
		return withBg(gtx, rgba(0xFFFFFF, 0x0D), 6, func(gtx C) D {
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return quoteBar(gtx, col) }),
				layout.Rigid(func(gtx C) D {
					return layout.Inset{Left: 8, Right: 10, Top: 5, Bottom: 6}.Layout(gtx, func(gtx C) D {
						txt := u.label(12, oneLine(m.ReplyText), colMuted, font.Normal, 2)
						txt.Truncator = "…"
						return column(gtx, gtx.Dp(1), u.label(11.5, name, col, font.SemiBold, 1).Layout, txt.Layout)
					})
				}),
			)
		})
	}
}

// quoteBar is the coloured stripe at the left edge of a quote.
func quoteBar(gtx C, col color.NRGBA) D {
	sz := image.Pt(gtx.Dp(3), gtx.Constraints.Min.Y)
	defer clip.RRect{Rect: image.Rectangle{Max: sz}, NW: 3, SW: 3}.Push(gtx.Ops).Pop()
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
