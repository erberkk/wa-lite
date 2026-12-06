package ui

import (
	"image"
	"sync/atomic"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"gioui.org/x/richtext"

	core "wa-lite/internal/app"
	"wa-lite/internal/platform/win32"
	"wa-lite/internal/store"
)

// UI holds widget state that must persist between frames.
type UI struct {
	a    *core.App
	th   *material.Theme
	imgs *imgCache

	// sidebar
	chatList     widget.List
	search       widget.Editor
	rowClicks    clickables
	loadingChats atomic.Bool
	badge        int // unread count shown on the taskbar button

	// open chat
	shownChat   string
	msgList     widget.List
	firstMsgID  string // to keep the view still when older messages are prepended
	anchorKey   string
	loadingMsgs atomic.Bool
	mediaBt     clickables
	saveBt      clickables
	sels        map[string]*widget.Selectable
	rich        map[string]*richtext.InteractiveText

	// composer
	composer widget.Editor
	attachBt widget.Clickable
	chipX    []widget.Clickable
	picking  atomic.Bool
	pasted   chan string // clipboard text, inserted on the UI goroutine
	mention  mentionState
	memberBt clickables

	// image viewer
	lb                          *store.Msg
	lbBack, lbSave, lbOpen, lbX widget.Clickable

	// login
	qrCode string
	qrOp   paint.ImageOp
}

// New creates the UI for a; invalidate requests a redraw.
func New(a *core.App, invalidate func()) *UI {
	u := &UI{
		a:         a,
		th:        newTheme(),
		imgs:      newImgCache(invalidate),
		rowClicks: clickables{},
		mediaBt:   clickables{},
		saveBt:    clickables{},
		memberBt:  clickables{},
		sels:      map[string]*widget.Selectable{},
		rich:      map[string]*richtext.InteractiveText{},
		pasted:    make(chan string, 4),
		mention:   newMention(),
	}
	u.chatList.Axis = layout.Vertical
	u.msgList.Axis = layout.Vertical
	u.msgList.ScrollToEnd = true
	u.search.SingleLine = true
	u.composer.Submit = true
	return u
}

// Layout draws one frame.
func (u *UI) Layout(gtx C) D {
	u.imgs.nextFrame()
	paint.Fill(gtx.Ops, colBg)
	s := u.a.Snapshot()

	if !s.Ready || !s.LoggedIn {
		return u.login(gtx, s)
	}
	if s.Unread != u.badge {
		u.badge = s.Unread
		win32.SetBadge(u.a.Window(), s.Unread)
	}
	if s.Selected != "" && u.a.Focused() {
		for _, c := range s.Chats {
			if c.JID == s.Selected && c.Unread > 0 {
				go u.a.MarkRead(c.JID)
			}
		}
	}

	return layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx C) D {
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(312), gtx.Constraints.Max.Y))
					fillRect(gtx, gtx.Constraints.Max, colSurface)
					return u.sidebar(gtx, s)
				}),
				layout.Rigid(vline),
				layout.Flexed(1, func(gtx C) D { return u.chat(gtx, s) }),
			)
		}),
		layout.Expanded(func(gtx C) D {
			if u.lb == nil {
				return D{}
			}
			return u.lightbox(gtx)
		}),
		layout.Expanded(func(gtx C) D { return u.toast(gtx, s.Toast) }),
	)
}

func (u *UI) toast(gtx C, msg string) D {
	if msg == "" {
		return D{}
	}
	return layout.S.Layout(gtx, func(gtx C) D {
		return layout.Inset{Bottom: 84}.Layout(gtx, func(gtx C) D {
			return surface(gtx, rgb(0x1A1A1F), rgb(0x2A2A31), 8, func(gtx C) D {
				return layout.Inset{Left: 14, Right: 14, Top: 8, Bottom: 8}.Layout(gtx,
					u.label(12.5, msg, colText, font.Medium, 1).Layout)
			})
		})
	})
}
