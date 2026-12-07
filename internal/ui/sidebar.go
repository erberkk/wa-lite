package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	core "wa-lite/internal/app"
	"wa-lite/internal/platform/win32"
	"wa-lite/internal/store"
)

func (u *UI) sidebar(gtx C, s core.Snapshot) D {
	for {
		if _, ok := u.search.Update(gtx); !ok {
			break
		}
	}
	if u.sbToggle.Clicked(gtx) {
		u.toggleSidebar()
	}
	if u.collapsed {
		return u.sidebarRail(gtx, s)
	}
	if u.archBack.Clicked(gtx) {
		u.filter = 0
		u.a.ShowArchive(false)
	}
	if u.archOpen.Clicked(gtx) {
		u.filter = 0
		u.a.ShowArchive(true)
	}
	for i := range u.filterBt {
		if u.filterBt[i].Clicked(gtx) {
			u.filter = i
		}
	}

	q := strings.ToLower(strings.TrimSpace(u.search.Text()))
	chats := u.visibleChats(s, q)
	showArchive := !s.ArchiveView && s.ArchivedCount > 0 && q == "" && u.filter == 0

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.sidebarHeader(gtx, s) }),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 12, Right: 12, Bottom: 8}.Layout(gtx, func(gtx C) D {
				return surface(gtx, colInput, colBorder, 7, func(gtx C) D {
					return layout.Inset{Left: 9, Right: 10, Top: 6, Bottom: 6}.Layout(gtx, func(gtx C) D {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx C) D { return strokeIcon(gtx, 15, colFaint, icSearch) }),
							layout.Rigid(layout.Spacer{Width: 7}.Layout),
							layout.Flexed(1, func(gtx C) D { return u.editor(gtx, &u.search, "Ara") }),
							layout.Rigid(func(gtx C) D {
								if u.search.Len() > 0 {
									return D{}
								}
								return u.label(10.5, "Ctrl K", colFaint, font.Medium, 1).Layout(gtx)
							}),
						)
					})
				})
			})
		}),
		layout.Rigid(func(gtx C) D {
			if s.ArchiveView {
				return D{}
			}
			return u.filterBar(gtx)
		}),
		layout.Flexed(1, func(gtx C) D {
			if len(chats) == 0 && !showArchive {
				return layout.Inset{Top: 20, Left: 16, Right: 16}.Layout(gtx, func(gtx C) D {
					msg := "Sohbetler telefondan yükleniyor…"
					switch {
					case q != "" || u.filter != 0:
						msg = "Sonuç yok"
					case s.ArchiveView:
						msg = "Arşiv boş"
					}
					return u.label(12, msg, colFaint, font.Normal, 0).Layout(gtx)
				})
			}
			n := len(chats)
			if showArchive {
				n++
			}
			d := layout.Inset{Top: 4, Bottom: 6}.Layout(gtx, func(gtx C) D {
				ls := material.List(u.th, &u.chatList)
				styleScroll(&ls)
				return ls.Layout(gtx, n, func(gtx C, i int) D {
					if showArchive {
						if i == 0 {
							return u.archiveRow(gtx, s.ArchivedCount)
						}
						i--
					}
					return u.chatRow(gtx, s, chats[i], chats[i].JID == s.Selected)
				})
			})
			// paging: fetch the next page when the end comes into view
			if p := u.chatList.Position; s.ChatsMore && p.First+p.Count >= n-8 {
				u.loadMoreChats(false)
			}
			return d
		}),
		layout.Rigid(func(gtx C) D { return u.updateBar(gtx, s) }),
	)
}

// updateBar offers a downloaded new release at the foot of the sidebar.
func (u *UI) updateBar(gtx C, s core.Snapshot) D {
	if s.UpdateTag == "" {
		return D{}
	}
	if u.updateBt.Clicked(gtx) && !s.Updating {
		go func() {
			if u.a.ApplyUpdate() {
				win32.Quit() // the new version is starting and waits for this one to exit
				u.a.Shutdown()
				os.Exit(0)
			}
		}()
	}
	return layout.Inset{Left: 12, Right: 12, Top: 4, Bottom: 12}.Layout(gtx, func(gtx C) D {
		return surface(gtx, colInput, colBorder, 7, func(gtx C) D {
			return layout.Inset{Left: 12, Right: 6, Top: 6, Bottom: 6}.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D {
						return column(gtx, 1,
							u.label(12, "Yeni sürüm hazır", colText, font.Medium, 1).Layout,
							u.label(11, s.UpdateTag, colFaint, font.Normal, 1).Layout,
						)
					}),
					layout.Rigid(func(gtx C) D {
						txt := "Güncelle"
						if s.Updating {
							txt = "Güncelleniyor…"
						}
						cl := &u.updateBt
						return cl.Layout(gtx, func(gtx C) D {
							return withBg(gtx, hoverBg(gtx, cl, colAccent, mix(colAccent, colWhite, .12), mix(colAccent, colWhite, .2)), 6, func(gtx C) D {
								return layout.Inset{Left: 12, Right: 12, Top: 6, Bottom: 6}.Layout(gtx,
									u.label(12, txt, colWhite, font.Medium, 1).Layout)
							})
						})
					}),
				)
			})
		})
	})
}

// visibleChats applies the search text and the filter tab.
func (u *UI) visibleChats(s core.Snapshot, q string) []store.Chat {
	if q == "" && u.filter == 0 {
		return s.Chats
	}
	if s.ChatsMore { // these must see every chat, not just the loaded pages
		u.loadMoreChats(true)
	}
	var f []store.Chat
	for _, c := range s.Chats {
		switch {
		case u.filter == 1 && c.Unread == 0:
			continue
		case u.filter == 2 && !isGroup(c.JID):
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(c.Name), q) && !strings.Contains(c.JID, q) {
			continue
		}
		f = append(f, c)
	}
	return f
}

// filterBar is the row of tabs under the search box.
func (u *UI) filterBar(gtx C) D {
	names := [3]string{"Tümü", "Okunmamış", "Gruplar"}
	var kids []layout.FlexChild
	for i := range names {
		kids = append(kids, layout.Rigid(func(gtx C) D {
			cl := &u.filterBt[i]
			return layout.Inset{Right: 4}.Layout(gtx, func(gtx C) D {
				return cl.Layout(gtx, func(gtx C) D {
					bg, col := color.NRGBA{}, colMuted
					switch {
					case u.filter == i:
						bg, col = colSel, colText
					default:
						bg = hoverBg(gtx, cl, bg, colHover, colSel)
					}
					return withBg(gtx, bg, 6, func(gtx C) D {
						return layout.Inset{Left: 9, Right: 9, Top: 4, Bottom: 4}.Layout(gtx,
							u.label(11.5, names[i], col, font.Medium, 1).Layout)
					})
				})
			})
		}))
	}
	return layout.Inset{Left: 12, Right: 12, Bottom: 6}.Layout(gtx, func(gtx C) D {
		return layout.Flex{}.Layout(gtx, kids...)
	})
}

// archiveRow opens the archive from the top of the list.
func (u *UI) archiveRow(gtx C, n int) D {
	cl := &u.archOpen
	return layout.Inset{Left: 6, Right: 6, Top: 1, Bottom: 1}.Layout(gtx, func(gtx C) D {
		return cl.Layout(gtx, func(gtx C) D {
			bg := color.NRGBA{}
			bg = hoverBg(gtx, cl, bg, colHover, colSel)
			return withBg(gtx, bg, 7, func(gtx C) D {
				return layout.Inset{Left: 8, Right: 12, Top: 9, Bottom: 9}.Layout(gtx, func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx C) D {
							return layout.Inset{Left: 6, Right: 6}.Layout(gtx, func(gtx C) D {
								return strokeIcon(gtx, 20, colMuted, icArchive)
							})
						}),
						layout.Rigid(layout.Spacer{Width: 10}.Layout),
						layout.Flexed(1, u.label(13, "Arşivlenenler", colSoft, font.Medium, 1).Layout),
						layout.Rigid(u.label(11.5, strconv.Itoa(n), colFaint, font.Medium, 1).Layout),
					)
				})
			})
		})
	})
}

// sidebarRail is the collapsed sidebar: only avatars.
func (u *UI) sidebarRail(gtx C, s core.Snapshot) D {
	chats := s.Chats
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Top: 12, Bottom: 10}.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Center.Layout(gtx, func(gtx C) D {
					return u.iconButton(gtx, &u.sbToggle, icSidebar, 32, colMuted, colHover)
				})
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			ls := material.List(u.th, &u.chatList)
			styleScroll(&ls)
			d := ls.Layout(gtx, len(chats), func(gtx C, i int) D {
				c := chats[i]
				cl := u.rowClicks.get(c.JID)
				if cl.Clicked(gtx) && c.JID != s.Selected {
					u.a.SelectChat(c.JID)
				}
				sel := c.JID == s.Selected
				return layout.Inset{Left: 8, Right: 8, Top: 2, Bottom: 2}.Layout(gtx, func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					d := cl.Layout(gtx, func(gtx C) D {
						bg := color.NRGBA{}
						switch {
						case sel:
							bg = colSel
						default:
							bg = hoverBg(gtx, cl, bg, colHover, colSel)
						}
						return withBg(gtx, bg, 9, func(gtx C) D {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return layout.Inset{Top: 6, Bottom: 6}.Layout(gtx, func(gtx C) D {
								return layout.Center.Layout(gtx, func(gtx C) D {
									return layout.Stack{Alignment: layout.NE}.Layout(gtx,
										layout.Stacked(func(gtx C) D { return u.avatar(gtx, s, c.JID, c.Name, 38) }),
										layout.Stacked(func(gtx C) D {
											if c.Unread == 0 {
												return D{}
											}
											return surface(gtx, colAccent, colSurface, 5, func(gtx C) D {
												return dot(gtx, colAccent, 9)
											})
										}),
									)
								})
							})
						})
					})
					u.watchChat(gtx, c, d.Size)
					return d
				})
			})
			if p := u.chatList.Position; s.ChatsMore && p.First+p.Count >= len(chats)-8 {
				u.loadMoreChats(false)
			}
			return d
		}),
	)
}

func toggleFile() string { return filepath.Join(core.DataDir(), "sidebar-collapsed") }

func loadCollapsed() bool {
	_, err := os.Stat(toggleFile())
	return err == nil
}

// toggleSidebar collapses or expands the sidebar and remembers the choice.
func (u *UI) toggleSidebar() {
	u.collapsed = !u.collapsed
	if u.collapsed {
		os.WriteFile(toggleFile(), nil, 0o600)
	} else {
		os.Remove(toggleFile())
	}
}

// shortcuts handles window-wide keys: Ctrl+B folds the sidebar, Ctrl+K searches.
func (u *UI) shortcuts(gtx C) {
	for _, tag := range []event.Tag{&u.composer, &u.search} {
		for {
			ev, ok := gtx.Event(
				key.Filter{Focus: tag, Name: "B", Required: key.ModShortcut},
				key.Filter{Focus: tag, Name: "K", Required: key.ModShortcut},
			)
			if !ok {
				break
			}
			if e, ok := ev.(key.Event); ok && e.State == key.Press {
				if e.Name == "B" {
					u.toggleSidebar()
				} else {
					u.collapsed = false
					os.Remove(toggleFile())
					gtx.Execute(key.FocusCmd{Tag: &u.search})
				}
			}
		}
	}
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

func (u *UI) sidebarHeader(gtx C, s core.Snapshot) D {
	return layout.Inset{Left: 10, Right: 14, Top: 10, Bottom: 8}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				if s.ArchiveView {
					return u.iconButton(gtx, &u.archBack, icBack, 30, colSoft, colHover)
				}
				return u.iconButton(gtx, &u.sbToggle, icSidebar, 30, colMuted, colHover)
			}),
			layout.Rigid(layout.Spacer{Width: 6}.Layout),
			layout.Flexed(1, func(gtx C) D {
				t := "Sohbetler"
				if s.ArchiveView {
					t = "Arşiv"
				}
				return u.label(13.5, t, colText, font.SemiBold, 1).Layout(gtx)
			}),
			layout.Rigid(func(gtx C) D {
				// nothing while connected; only a problem is worth showing
				if s.Status == core.StatusOnline {
					return D{}
				}
				return u.label(11, s.Status, colFaint, font.Medium, 1).Layout(gtx)
			}),
		)
	})
}

func (u *UI) chatRow(gtx C, s core.Snapshot, c store.Chat, selected bool) D {
	cl := u.rowClicks.get(c.JID)
	dragging := u.ctx.pdLive && u.ctx.pdKey == c.JID
	if cl.Clicked(gtx) && !selected && !dragging && gtx.Now.Sub(u.ctx.pdEnd) > 400*time.Millisecond {
		u.a.SelectChat(c.JID)
	}
	return layout.Inset{Left: 6, Right: 6, Top: 1, Bottom: 1}.Layout(gtx, func(gtx C) D {
		d := cl.Layout(gtx, func(gtx C) D {
			bg := color.NRGBA{}
			switch {
			case dragging:
				bg = colSel
			case selected:
				bg = colSel
			default:
				bg = hoverBg(gtx, cl, bg, colHover, colSel)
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
										layout.Rigid(func(gtx C) D {
											if !c.Pinned {
												return D{}
											}
											return layout.Inset{Right: 5}.Layout(gtx, func(gtx C) D { return strokeIcon(gtx, 12, colMuted, icPin) })
										}),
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
		u.watchChat(gtx, c, d.Size)
		if dragging {
			u.dropLine(gtx, d.Size.Y+gtx.Dp(2))
		}
		return d
	})
}

// dropLine marks where a dragged pinned chat will land.
func (u *UI) dropLine(gtx C, rowH int) {
	steps := int(math.Round(float64(u.ctx.pdDy) / float64(rowH)))
	if steps == 0 {
		return
	}
	y := steps * rowH
	if steps > 0 {
		y += rowH - gtx.Dp(2)
	}
	t := offset(gtx, image.Pt(gtx.Dp(8), y))
	fillRR(gtx, image.Pt(gtx.Constraints.Max.X-gtx.Dp(16), gtx.Dp(2)), colAccent, 1)
	t()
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
