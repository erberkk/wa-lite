package ui

import (
	"image"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/paint"
	"gioui.org/widget"
	qrcode "github.com/skip2/go-qrcode"

	core "wa-lite/internal/app"
)

// login is the pairing screen: instructions and the QR code to scan.
func (u *UI) login(gtx C, s core.Snapshot) D {
	return layout.Center.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min = image.Point{}
		gtx.Constraints.Max.X = gtx.Dp(320)
		body := []layout.FlexChild{
			layout.Rigid(u.label(17, "Telefonunu bağla", colText, font.SemiBold, 1).Layout),
			layout.Rigid(layout.Spacer{Height: 6}.Layout),
			layout.Rigid(u.label(12.5, "WhatsApp → Ayarlar → Bağlı cihazlar → Cihaz bağla, sonra bu kodu okut.", colMuted, font.Normal, 0).Layout),
			layout.Rigid(layout.Spacer{Height: 22}.Layout),
		}
		switch {
		case s.Err != "":
			body = append(body, layout.Rigid(u.label(12.5, s.Err, colRed, font.Normal, 0).Layout))
		case s.QR != "":
			if s.QR != u.qrCode {
				if q, err := qrcode.New(s.QR, qrcode.Medium); err == nil {
					q.DisableBorder = true
					u.qrOp = paint.NewImageOp(q.Image(512))
					u.qrOp.Filter = paint.FilterNearest
					u.qrCode = s.QR
				}
			}
			body = append(body, layout.Rigid(func(gtx C) D {
				return withBg(gtx, colWhite, 10, func(gtx C) D {
					return layout.UniformInset(16).Layout(gtx, func(gtx C) D {
						gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(232), gtx.Dp(232)))
						return widget.Image{Src: u.qrOp, Fit: widget.Contain, Position: layout.Center}.Layout(gtx)
					})
				})
			}))
		default:
			body = append(body, layout.Rigid(func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return dot(gtx, colAmber, 6) }),
					layout.Rigid(layout.Spacer{Width: 8}.Layout),
					layout.Rigid(u.label(12.5, "Bağlanıyor…", colMuted, font.Normal, 1).Layout),
				)
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, body...)
	})
}
