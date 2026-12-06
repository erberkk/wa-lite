package ui

import (
	"fmt"
	"image"
	"image/color"
	"path/filepath"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	core "wa-lite/internal/app"
	"wa-lite/internal/imaging"
	"wa-lite/internal/platform/win32"
)

const (
	stickerCell = 76 // dp, one grid cell
	stickerPane = 232
)

// stickerPanel is the tray above the composer: every sticker this device
// knows, newest first; a click sends it.
func (u *UI) stickerPanel(gtx C, s core.Snapshot) D {
	if !u.stickerOpen {
		return D{}
	}
	if u.stickAdd.Clicked(gtx) && !u.picking.Swap(true) {
		go func() {
			defer u.picking.Store(false)
			files := win32.PickFiles(u.a.Window())
			var webps []string
			for _, f := range files {
				if strings.EqualFold(filepath.Ext(f), ".webp") {
					webps = append(webps, f)
				}
			}
			if len(webps) == 0 && len(files) > 0 {
				u.a.ShowToast("Çıkartma için .webp dosyası seç")
				return
			}
			if u.a.AddStickers(webps) > 0 {
				u.stickers = core.Stickers()
				u.imgs.inv()
			}
		}()
	}
	return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx C) D {
		return surface(gtx, rgb(0x0B0B0D), rgb(0x232327), 10, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			cols := max(gtx.Constraints.Max.X/gtx.Dp(stickerCell), 1)
			rows := max((len(u.stickers)+cols-1)/cols, 1)
			h := min(gtx.Dp(unit.Dp(40+rows*stickerCell+8)), gtx.Dp(stickerPane))
			if len(u.stickers) == 0 {
				h = gtx.Dp(110)
			}
			gtx.Constraints.Max.Y, gtx.Constraints.Min.Y = h, h
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return layout.Inset{Left: 14, Right: 8, Top: 6, Bottom: 2}.Layout(gtx, func(gtx C) D {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, u.label(12, "Çıkartmalar", colSoft, font.SemiBold, 1).Layout),
							layout.Rigid(func(gtx C) D { return u.iconButton(gtx, &u.stickAdd, icPlus, 28, colMuted, colHover) }),
						)
					})
				}),
				layout.Flexed(1, func(gtx C) D { return u.stickerGrid(gtx, s) }),
			)
		})
	})
}

func (u *UI) stickerGrid(gtx C, s core.Snapshot) D {
	if len(u.stickers) == 0 {
		return layout.Center.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Max.X = gtx.Dp(300)
			return u.label(12, "Henüz çıkartma yok. Sohbetlerde gördüğün çıkartmalar burada birikir; ayrıca + ile .webp ekleyebilirsin.",
				colFaint, font.Normal, 0).Layout(gtx)
		})
	}
	cell := gtx.Dp(stickerCell)
	cols := max(gtx.Constraints.Max.X/cell, 1)
	rows := (len(u.stickers) + cols - 1) / cols
	ls := material.List(u.th, &u.stickList)
	styleScroll(&ls)
	return layout.Inset{Left: 6, Right: 6, Bottom: 6}.Layout(gtx, func(gtx C) D {
		return ls.Layout(gtx, rows, func(gtx C, r int) D {
			var kids []layout.FlexChild
			for c := 0; c < cols; c++ {
				i := r*cols + c
				if i >= len(u.stickers) {
					break
				}
				p := u.stickers[i]
				kids = append(kids, layout.Rigid(func(gtx C) D { return u.stickerCellView(gtx, s, p, cell) }))
			}
			return layout.Flex{}.Layout(gtx, kids...)
		})
	})
}

func (u *UI) stickerCellView(gtx C, s core.Snapshot, path string, cell int) D {
	cl := u.stickBt.get(path)
	if cl.Clicked(gtx) {
		chat, reply := s.Selected, u.replyTo()
		go u.a.SendSticker(chat, path, reply)
		u.replying = nil
		u.stickerOpen = false
	}
	box := image.Pt(cell, cell)
	px := cell - gtx.Dp(12)
	e := u.imgs.get(fmt.Sprintf("s:%s:%d", path, px), func() (image.Image, error) {
		img, err := imaging.DecodeFile(path)
		if err != nil {
			return nil, err
		}
		return imaging.Fit(img, image.Pt(px, px)), nil
	})
	return cl.Layout(gtx, func(gtx C) D {
		gtx.Constraints = layout.Exact(box)
		if bg := hoverBg(gtx, cl, color.NRGBA{}, colSel, colBorder); bg.A > 0 {
			fillRR(gtx, box, bg, 8)
		}
		if e.ok {
			defer clip.Rect{Max: box}.Push(gtx.Ops).Pop()
			layout.Center.Layout(gtx, func(gtx C) D {
				return widget.Image{Src: e.op, Fit: widget.Contain}.Layout(gtx)
			})
		}
		return D{Size: box}
	})
}
