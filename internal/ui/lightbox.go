package ui

import (
	"fmt"
	"image"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"

	"wa-lite/internal/imaging"
)

// lightbox shows a photo over the window. Click outside or Esc closes it.
func (u *UI) lightbox(gtx C) D {
	m := *u.lb
	if u.lbBack.Clicked(gtx) || u.lbX.Clicked(gtx) {
		u.lb = nil
		return D{}
	}
	if u.lbSave.Clicked(gtx) {
		go u.a.SaveMedia(m)
	}
	if u.lbOpen.Clicked(gtx) {
		go u.a.OpenMedia(m)
	}
	for {
		ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			u.lb = nil
			return D{}
		}
	}

	full := gtx.Constraints.Max
	u.lbBack.Layout(gtx, func(gtx C) D {
		fillRect(gtx, full, rgba(0x050506, 0xEB))
		return D{Size: full}
	})
	pad := gtx.Dp(56)
	// decode at the viewer's size, rounded so window resizes don't re-decode every frame
	step := gtx.Dp(160)
	area := image.Pt(max((full.X-2*pad)/step*step, 1), max((full.Y-2*pad)/step*step, 1))
	e := u.imgs.get(fmt.Sprintf("l:%s:%dx%d", m.Key(), area.X, area.Y), func() (image.Image, error) {
		p, err := u.a.EnsureLocal(m)
		if err != nil {
			return nil, err
		}
		img, err := imaging.DecodeFile(p)
		if err != nil {
			return nil, err
		}
		return imaging.Fit(img, area), nil
	})
	layout.Center.Layout(gtx, func(gtx C) D {
		if !e.ok {
			return u.label(12.5, "Yükleniyor…", colMuted, font.Normal, 1).Layout(gtx)
		}
		gtx.Constraints = layout.Exact(e.size)
		return widget.Image{Src: e.op, Fit: widget.Contain}.Layout(gtx)
	})
	return layout.NE.Layout(gtx, func(gtx C) D {
		return layout.UniformInset(12).Layout(gtx, func(gtx C) D {
			return surface(gtx, rgb(0x0B0B0D), colBorder, 8, func(gtx C) D {
				return layout.UniformInset(3).Layout(gtx, func(gtx C) D {
					return layout.Flex{}.Layout(gtx,
						layout.Rigid(func(gtx C) D { return u.iconButton(gtx, &u.lbSave, icDownload, 30, colSoft, colSel) }),
						layout.Rigid(func(gtx C) D { return u.iconButton(gtx, &u.lbOpen, icExternal, 30, colSoft, colSel) }),
						layout.Rigid(func(gtx C) D { return u.iconButton(gtx, &u.lbX, icClose, 30, colSoft, colSel) }),
					)
				})
			})
		})
	})
}
