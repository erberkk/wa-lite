package ui

import (
	"fmt"
	"image"
	"image/color"
	"strconv"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	core "wa-lite/internal/app"
	"wa-lite/internal/store"
)

func (u *UI) sidebar(gtx C, s core.Snapshot) D {
	for {
		if _, ok := u.search.Update(gtx); !ok {
			break
		}
	}
	q := strings.ToLower(strings.TrimSpace(u.search.Text()))
	chats := s.Chats
	if q != "" {
		if s.ChatsMore { // search must see every chat, not just the loaded pages
			u.loadMoreChats(true)
		}
		var f []store.Chat
		for _, c := range chats {
			if strings.Contains(strings.ToLower(c.Name), q) || strings.Contains(c.JID, q) {
				f = append(f, c)
			}
		}
		chats = f
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.sidebarHeader(gtx, s.Status) }),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 12, Right: 12, Bottom: 10}.Layout(gtx, func(gtx C) D {
				return surface(gtx, colInput, colBorder, 6, func(gtx C) D {
					return layout.Inset{Left: 8, Right: 10, Top: 6, Bottom: 6}.Layout(gtx, func(gtx C) D {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx C) D { return strokeIcon(gtx, 15, colFaint, icSearch) }),
							layout.Rigid(layout.Spacer{Width: 6}.Layout),
							layout.Flexed(1, func(gtx C) D { return u.editor(gtx, &u.search, "Ara") }),
						)
					})
				})
			})
		}),
		layout.Rigid(hline),
		layout.Flexed(1, func(gtx C) D {
			if len(chats) == 0 {
				return layout.Inset{Top: 20, Left: 16, Right: 16}.Layout(gtx, func(gtx C) D {
					msg := "Sohbetler telefondan yükleniyor…"
					if q != "" {
						msg = "Sonuç yok"
					}
					return u.label(12, msg, colFaint, font.Normal, 0).Layout(gtx)
				})
			}
			d := layout.Inset{Top: 6, Bottom: 6}.Layout(gtx, func(gtx C) D {
				ls := material.List(u.th, &u.chatList)
				styleScroll(&ls)
				return ls.Layout(gtx, len(chats), func(gtx C, i int) D {
					return u.chatRow(gtx, s, chats[i], chats[i].JID == s.Selected)
				})
			})
			// paging: fetch the next page when the end comes into view
			if p := u.chatList.Position; s.ChatsMore && p.First+p.Count >= len(chats)-8 {
				u.loadMoreChats(false)
			}
			return d
		}),
	)
}

func (u *UI) loadMoreChats(all bool) {
	if u.loadingChats.Swap(true) {
		return
	}
	go func() {
		defer u.loadingChats.Store(false)
		u.a.LoadMoreChats(all)
	}()
}

func (u *UI) sidebarHeader(gtx C, status string) D {
	return layout.Inset{Left: 16, Right: 14, Top: 12, Bottom: 10}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, u.label(13, "Sohbetler", colText, font.SemiBold, 1).Layout),
			layout.Rigid(func(gtx C) D {
				col := colAmber
				switch status {
				case core.StatusOnline:
					col = colGreen
				case core.StatusOffline:
					col = colRed
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return dot(gtx, col, 6) }),
					layout.Rigid(layout.Spacer{Width: 6}.Layout),
					layout.Rigid(u.label(11, status, colFaint, font.Medium, 1).Layout),
				)
			}),
		)
	})
}

func (u *UI) chatRow(gtx C, s core.Snapshot, c store.Chat, selected bool) D {
	cl := u.rowClicks.get(c.JID)
	if cl.Clicked(gtx) && !selected {
		u.a.SelectChat(c.JID)
	}
	return layout.Inset{Left: 6, Right: 6, Top: 1, Bottom: 1}.Layout(gtx, func(gtx C) D {
		return cl.Layout(gtx, func(gtx C) D {
			bg := color.NRGBA{}
			switch {
			case selected:
				bg = colSel
			case cl.Hovered():
				bg = colHover
			}
			return withBg(gtx, bg, 6, func(gtx C) D {
				return layout.Inset{Left: 8, Right: 10, Top: 8, Bottom: 8}.Layout(gtx, func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					nameW, prevCol := font.Medium, colMuted
					if c.Unread > 0 {
						nameW, prevCol = font.SemiBold, colSoft
					}
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx C) D { return u.avatar(gtx, s, c.JID, c.Name, 36) }),
						layout.Rigid(layout.Spacer{Width: 10}.Layout),
						layout.Flexed(1, func(gtx C) D {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx C) D {
									return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
										layout.Flexed(1, u.label(13, c.Name, colText, nameW, 1).Layout),
										layout.Rigid(layout.Spacer{Width: 8}.Layout),
										layout.Rigid(u.label(11, listTime(c.LastTS), colFaint, font.Normal, 1).Layout),
									)
								}),
								layout.Rigid(layout.Spacer{Height: 3}.Layout),
								layout.Rigid(func(gtx C) D {
									return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
										layout.Flexed(1, u.label(12, oneLine(c.LastText), prevCol, font.Normal, 1).Layout),
										layout.Rigid(func(gtx C) D { return u.unreadBadge(gtx, c.Unread) }),
									)
								}),
							)
						}),
					)
				})
			})
		})
	})
}

func (u *UI) unreadBadge(gtx C, n int) D {
	if n == 0 {
		return D{}
	}
	return layout.Inset{Left: 8}.Layout(gtx, func(gtx C) D {
		return withBg(gtx, colAccent, 8, func(gtx C) D {
			return layout.Inset{Left: 6, Right: 6, Top: 1, Bottom: 1}.Layout(gtx,
				u.label(10.5, strconv.Itoa(n), colWhite, font.SemiBold, 1).Layout)
		})
	})
}

// avatar draws a round profile picture, or coloured initials while there is none.
func (u *UI) avatar(gtx C, s core.Snapshot, jid, name string, size unit.Dp) D {
	px := gtx.Dp(size)
	sz := image.Pt(px, px)
	online := 0
	if s.Status == core.StatusOnline {
		online = 1 // refetch once connected
	}
	k := fmt.Sprintf("a:%s:%d:%d:%d", jid, px, core.AvatarVersion(jid), online)
	e := u.imgs.get(k, func() (image.Image, error) { return u.a.Avatar(jid, px) })
	defer clip.Ellipse{Max: sz}.Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(sz)
	if e.ok {
		widget.Image{Src: e.op, Fit: widget.Fill}.Layout(gtx)
		return D{Size: sz}
	}
	paint.Fill(gtx.Ops, hueFor(jid))
	layout.Center.Layout(gtx, u.label(unit.Sp(float32(size)*0.38), initials(name), colWhite, font.SemiBold, 1).Layout)
	return D{Size: sz}
}
