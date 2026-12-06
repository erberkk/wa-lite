package ui

import (
	"fmt"
	"io"
	"strings"
	"time"

	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"

	"wa-lite/internal/store"
)

// msgSel is a drag selection over whole messages: press in the list, drag
// across rows, Ctrl+C copies them as text. A drag inside one row is left to
// that bubble's own text selection.
type msgSel struct {
	tag      byte
	down     bool // primary button held
	pressY   float32
	dragY0   float32 // first drag position (drag and press use different spaces)
	haveDrag bool
	curY     float32
	anchor   string // message key where the drag started
	cur      string // message key under the pointer
	active   bool   // spans more than one row, or was made one
	rowH     map[int]int
}

func (u *UI) selClear() {
	u.msel.active, u.msel.down, u.msel.anchor, u.msel.cur = false, false, "", ""
}

// rowAt finds the row under y (list coordinates).
func (u *UI) rowAt(rows []row, y float32) int {
	p := u.msgList.Position
	y0 := float32(-p.Offset)
	for i := p.First; i < len(rows); i++ {
		h := float32(u.msel.rowH[i])
		if y < y0+h {
			return i
		}
		y0 += h
	}
	return len(rows) - 1
}

// selRange returns the selected row indices (lo > hi when nothing is selected).
func (u *UI) selRange(rows []row) (lo, hi int) {
	if !u.msel.active {
		return 1, 0
	}
	a, b := -1, -1
	for i, r := range rows {
		if r.day != "" {
			continue
		}
		if r.msg.Key() == u.msel.anchor {
			a = i
		}
		if r.msg.Key() == u.msel.cur {
			b = i
		}
	}
	if a < 0 || b < 0 {
		return 1, 0
	}
	return min(a, b), max(a, b)
}

// selectionText is the selected messages, one per line.
func (u *UI) selectionText(rows []row) string {
	lo, hi := u.selRange(rows)
	var sb strings.Builder
	for i := lo; i <= hi && i < len(rows); i++ {
		m := rows[i].msg
		if rows[i].day != "" {
			continue
		}
		who := m.SenderName
		if m.FromMe {
			who = "Ben"
		}
		txt := m.Text
		if txt == "" {
			txt = store.Preview(m)
		}
		if sb.Len() > 0 {
			sb.WriteByte('\n')
		}
		fmt.Fprintf(&sb, "[%s] %s: %s", time.Unix(m.TS, 0).Format("15:04"), who, txt)
	}
	return sb.String()
}

// handleSelection runs before the list is drawn; it reads the pointer events of
// the previous frame's overlay and the copy shortcut.
func (u *UI) handleSelection(gtx C, rows []row, viewH int) {
	s := &u.msel
	if s.rowH == nil {
		s.rowH = map[int]int{}
	}
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &s.tag,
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
			if !e.Buttons.Contain(pointer.ButtonPrimary) {
				continue
			}
			u.selClear()
			gtx.Execute(key.FocusCmd{Tag: &u.composer}) // so Ctrl+C reaches us
			s.down, s.haveDrag, s.pressY = true, false, e.Position.Y
			if i := u.rowAt(rows, e.Position.Y); i >= 0 && i < len(rows) && rows[i].day == "" {
				s.anchor = rows[i].msg.Key()
			}
		case pointer.Drag:
			if !s.down || s.anchor == "" {
				continue
			}
			if !s.haveDrag {
				s.dragY0, s.haveDrag = e.Position.Y, true
			}
			s.curY = s.pressY + (e.Position.Y - s.dragY0)
		case pointer.Release, pointer.Cancel:
			s.down, s.haveDrag = false, false
		}
	}
	if s.down && s.haveDrag {
		y := min(max(s.curY, 0), float32(viewH-1))
		i := u.rowAt(rows, y)
		for i >= 0 && i < len(rows) && rows[i].day != "" { // skip date separators
			if s.curY > s.pressY {
				i--
			} else {
				i++
			}
		}
		if i >= 0 && i < len(rows) {
			if k := rows[i].msg.Key(); k != s.anchor || s.active {
				s.cur, s.active = k, true
			}
		}
		// dragging past an edge scrolls
		switch {
		case s.curY < 0:
			u.msgList.ScrollBy(-0.12)
			gtx.Execute(op.InvalidateCmd{})
		case s.curY > float32(viewH):
			u.msgList.ScrollBy(0.12)
			gtx.Execute(op.InvalidateCmd{})
		}
	}

	filters := []event.Filter{key.Filter{Focus: &u.composer, Name: "C", Required: key.ModShortcut}}
	if s.active {
		filters = append(filters, key.Filter{Focus: &u.composer, Name: key.NameEscape})
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		e, ok := ev.(key.Event)
		if !ok || e.State != key.Press {
			continue
		}
		switch {
		case e.Name == key.NameEscape:
			u.selClear()
		case s.active:
			gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(u.selectionText(rows)))})
			u.a.ShowToast("Mesajlar kopyalandı")
			u.selClear()
		default: // no message selection: plain copy of the composer's text
			if t := u.composer.SelectedText(); t != "" {
				gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(t))})
			}
		}
	}
}

// selOverlay sits above the list, sees every pointer event and lets it through.
func (u *UI) selOverlay(gtx C) {
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &u.msel.tag)
}

// selected washes a row that is part of the selection.
func (u *UI) selected(gtx C, w layout.Widget) D {
	return layout.Background{}.Layout(gtx, func(gtx C) D {
		c := colAccent
		c.A = 0x2E
		fillRR(gtx, gtx.Constraints.Min, c, 8)
		return D{Size: gtx.Constraints.Min}
	}, w)
}
