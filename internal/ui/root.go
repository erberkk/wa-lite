package ui

import (
	"image"
	"sync/atomic"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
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
	rich        map[string]*richtext.InteractiveText

	// composer
	composer widget.Editor
	attachBt widget.Clickable
	chipX    []widget.Clickable
	picking  atomic.Bool
	pasted   chan string // clipboard text, inserted on the UI goroutine
	mention  mentionState
	memberBt clickables
	editing  *store.Msg // own message being edited in the composer
	replying *store.Msg // message being answered in the composer
	replyX   widget.Clickable
	ctx      ctxMenu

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
					gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(300), gtx.Constraints.Max.Y))
					return u.sidebar(gtx, s)
				}),
				layout.Flexed(1, func(gtx C) D {
					return layout.Inset{Right: 8, Bottom: 8}.Layout(gtx, func(gtx C) D { return u.card(gtx, s) })
				}),
			)
		}),
		layout.Expanded(u.ctxLayer),
		layout.Expanded(func(gtx C) D {
			if u.lb == nil {
				return D{}
			}
			return u.lightbox(gtx)
		}),
		layout.Expanded(func(gtx C) D { return u.toast(gtx, s.Toast) }),
	)
}

// card is the chat panel: a rounded, hairline-bordered surface floating on the
// window background, like Linear's main pane.
func (u *UI) card(gtx C, s core.Snapshot) D {
	sz := gtx.Constraints.Max
	rect := image.Rectangle{Max: sz}
	r := gtx.Dp(10)
	func() {
		defer clip.UniformRRect(rect, r).Push(gtx.Ops).Pop()
		paint.Fill(gtx.Ops, colCard)
		gtx.Constraints = layout.Exact(sz)
		u.chat(gtx, s)
	}()
	paint.FillShape(gtx.Ops, colBorder, clip.Stroke{Path: clip.UniformRRect(rect, r).Path(gtx.Ops), Width: float32(gtx.Dp(1))}.Op())
	return D{Size: sz}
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
