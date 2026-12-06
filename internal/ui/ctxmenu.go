package ui

import (
	"image"
	"image/color"
	"io"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	core "wa-lite/internal/app"
	"wa-lite/internal/store"
)

// editWindow is how long WhatsApp lets you edit a sent message.
const editWindow = 15 * time.Minute

// Swipe-to-reply distances, in dp.
const (
	swipeTrigger = 34
	swipeMax     = 46
)

// ctxMenu is the right-click menu on a message, plus the swipe-to-reply drag.
type ctxMenu struct {
	open   bool
	msg    store.Msg
	pos    image.Point
	rect   image.Rectangle // last drawn menu, to tell clicks inside from outside
	target *store.Msg      // message under the pointer when the right button went down
	tags   map[string]*byte
	btn    [5]widget.Clickable

	// swipe: a message being dragged to the right
	swKey   string
	swX0    float32
	swY0    float32
	swDx    float32
	swLive  bool
	swStart bool // swX0/swY0 hold the first drag position
}

func (u *UI) swipeDx(m store.Msg) float32 {
	if u.ctx.swLive && u.ctx.swKey == m.Key() {
		return u.ctx.swDx
	}
	return 0
}

// watch makes a message react to the right button (menu) and to a rightward
// drag (reply). It sits above the message and lets every event through, so
// text selection and links keep working.
func (u *UI) watch(gtx C, m store.Msg, size image.Point) {
	c := &u.ctx
	if c.tags == nil {
		c.tags = map[string]*byte{}
	}
	k := m.Key()
	tag := c.tags[k]
	if tag == nil {
		tag = new(byte)
		c.tags[k] = tag
	}
	canSwipe := canReply(m)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: tag,
			Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch e.Kind {
		case pointer.Press:
			if e.Buttons.Contain(pointer.ButtonSecondary) {
				mm := m
				c.target = &mm
			} else if canSwipe && e.Buttons.Contain(pointer.ButtonPrimary) {
				c.swKey, c.swDx, c.swLive, c.swStart = k, 0, false, false
			}
		case pointer.Drag:
			if c.swKey != k || !canSwipe {
				continue
			}
			// Drag positions are not in the same space as Press/Release in
			// this Gio version, so measure from the first drag event.
			if !c.swStart {
				c.swX0, c.swY0, c.swStart = e.Position.X, e.Position.Y, true
				continue
			}
			dx, dy := e.Position.X-c.swX0, e.Position.Y-c.swY0
			if dy < 0 {
				dy = -dy
			}
			if !c.swLive && (dy > float32(gtx.Dp(14)) || dx < -float32(gtx.Dp(6))) {
				c.swKey = "" // a vertical or leftward drag: leave it to text selection
				continue
			}
			if dx > float32(gtx.Dp(10)) {
				c.swLive = true
			}
			if c.swLive {
				c.swDx = min(max(dx, 0), float32(gtx.Dp(swipeMax)))
			}
		case pointer.Release:
			if c.swKey == k && c.swLive && c.swDx >= float32(gtx.Dp(swipeTrigger)) {
				u.startReply(gtx, m)
			}
			c.swKey, c.swLive, c.swDx = "", false, 0
		case pointer.Cancel:
			c.swKey, c.swLive, c.swDx = "", false, 0
		}
	}
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, tag)
}

func canReply(m store.Msg) bool { return m.Kind != store.KindDeleted && m.Kind != store.KindViewOnce }
func canCopy(m store.Msg) bool  { return m.Text != "" && m.Kind != store.KindDeleted }
func canRevoke(m store.Msg) bool {
	return m.FromMe && m.Kind != store.KindDeleted && m.State == store.StateOK
}
func canEdit(m store.Msg) bool {
	return m.FromMe && m.Kind == store.KindText && m.State == store.StateOK &&
		time.Since(time.Unix(m.TS, 0)) < editWindow
}

// startReply quotes m in the composer.
func (u *UI) startReply(gtx C, m store.Msg) {
	u.replying, u.editing = &m, nil
	gtx.Execute(key.FocusCmd{Tag: &u.composer})
}

// replyAuthor is the name shown for the author of m.
func replyAuthor(s core.Snapshot, m store.Msg) string {
	switch {
	case m.FromMe:
		return "Sen"
	case m.SenderName != "":
		return m.SenderName
	}
	for _, c := range s.Chats {
		if c.JID == m.Chat {
			return c.Name
		}
	}
	return ""
}

type menuAction struct {
	label  string
	danger bool
	run    func(gtx C)
}

func (u *UI) menuActions(m store.Msg) []menuAction {
	var out []menuAction
	if canReply(m) {
		out = append(out, menuAction{label: "Yanıtla", run: func(gtx C) { u.startReply(gtx, m) }})
	}
	if canCopy(m) {
		out = append(out, menuAction{label: "Kopyala", run: func(gtx C) {
			gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(m.Text))})
		}})
	}
	if canEdit(m) {
		out = append(out, menuAction{label: "Düzenle", run: func(gtx C) {
			u.editing, u.replying = &m, nil
			u.composer.SetText(m.Text)
			n := len([]rune(m.Text))
			u.composer.SetCaret(n, n)
			gtx.Execute(key.FocusCmd{Tag: &u.composer})
		}})
	}
	out = append(out, menuAction{label: "Benden sil", danger: true, run: func(gtx C) { u.forget(m, false) }})
	if canRevoke(m) {
		out = append(out, menuAction{label: "Herkesten sil", danger: true, run: func(gtx C) { u.forget(m, true) }})
	}
	return out
}

func (u *UI) forget(m store.Msg, everyone bool) {
	if u.replying != nil && u.replying.Key() == m.Key() {
		u.replying = nil
	}
	if u.editing != nil && u.editing.Key() == m.Key() {
		u.editing = nil
		u.composer.SetText("")
	}
	go u.a.DeleteMessage(m.Chat, m.ID, everyone)
}

// ctxLayer opens and closes the menu and draws it above everything else.
func (u *UI) ctxLayer(gtx C) D {
	size := gtx.Constraints.Max
	c := &u.ctx
	// Whole-window watcher: gives window coordinates for the click.
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: c, Kinds: pointer.Press})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		pt := e.Position.Round()
		if c.open && pt.In(c.rect) {
			continue
		}
		c.open = false
		if e.Buttons.Contain(pointer.ButtonSecondary) && c.target != nil {
			c.open, c.msg, c.pos = true, *c.target, pt
		}
		c.target = nil
	}
	c.target = nil
	func() {
		defer pointer.PassOp{}.Push(gtx.Ops).Pop()
		defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
		event.Op(gtx.Ops, c)
	}()
	if !c.open {
		return D{Size: size}
	}
	for {
		ev, ok := gtx.Event(key.Filter{Focus: &u.composer, Name: key.NameEscape})
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			c.open = false
		}
	}

	acts := u.menuActions(c.msg)
	for i := range acts {
		if c.btn[i].Clicked(gtx) {
			acts[i].run(gtx)
			c.open = false
		}
	}
	if !c.open {
		return D{Size: size}
	}

	items := make([]layout.FlexChild, len(acts))
	for i, a := range acts {
		items[i] = layout.Rigid(func(gtx C) D { return u.menuItem(gtx, &c.btn[i], a.label, a.danger) })
	}
	w, h := gtx.Dp(172), gtx.Dp(unit.Dp(len(acts)*30+10))
	x := max(min(c.pos.X, size.X-w-gtx.Dp(8)), 0)
	y := max(min(c.pos.Y, size.Y-h-gtx.Dp(8)), 0)
	c.rect = image.Rect(x, y, x+w, y+h)
	defer offset(gtx, image.Pt(x, y))()
	gtx.Constraints = layout.Constraints{Max: image.Pt(w, size.Y)}
	surface(gtx, rgb(0x161618), rgb(0x2A2A2E), 8, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.UniformInset(4).Layout(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, items...)
		})
	})
	return D{Size: size}
}

func (u *UI) menuItem(gtx C, cl *widget.Clickable, text string, danger bool) D {
	return cl.Layout(gtx, func(gtx C) D {
		bg := color.NRGBA{}
		if cl.Hovered() {
			bg = colSel
		}
		col := colText
		if danger {
			col = colRed
		}
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return withBg(gtx, bg, 6, func(gtx C) D {
			return layout.Inset{Left: 10, Right: 10, Top: 6, Bottom: 6}.Layout(gtx,
				u.label(12.5, text, col, font.Medium, 1).Layout)
		})
	})
}

func offset(gtx C, p image.Point) func() {
	t := op.Offset(p).Push(gtx.Ops)
	return t.Pop
}
