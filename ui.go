package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"gioui.org/font"
	"gioui.org/font/opentype"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"gioui.org/x/richtext"
	qrcode "github.com/skip2/go-qrcode"
)

type (
	C = layout.Context
	D = layout.Dimensions
)

func rgb(c uint32) color.NRGBA {
	return color.NRGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 0xff}
}

func rgba(c uint32, a uint8) color.NRGBA {
	n := rgb(c)
	n.A = a
	return n
}

// Palette. Caption, sidebar and chat header share one surface so the native title bar blends in.
const (
	hexSurface = 0x101013
	hexBg      = 0x0A0A0C
	hexBorder  = 0x1F1F24
	hexMuted   = 0x8E9099
)

var (
	colSurface  = rgb(hexSurface)
	colBg       = rgb(hexBg)
	colBorder   = rgb(hexBorder)
	colHover    = rgb(0x17171B)
	colSel      = rgb(0x1D1D23)
	colInput    = rgb(0x141418)
	colText     = rgb(0xEDEDEF)
	colSoft     = rgb(0xB9BBC4)
	colMuted    = rgb(hexMuted)
	colFaint    = rgb(0x5F616B)
	colAccent   = rgb(0x7B82E6)
	colMine     = rgb(0x1E2136)
	colMineLine = rgb(0x2A2E4A)
	colTheirs   = rgb(0x141418)
	colGreen    = rgb(0x4CB782)
	colAmber    = rgb(0xD9A440)
	colRed      = rgb(0xE5484D)
	colRead     = rgb(0x5BA8F5)
	colWhite    = rgb(0xFFFFFF)
)

var (
	//go:embed assets/fonts/Inter-Regular.ttf
	fontRegular []byte
	//go:embed assets/fonts/Inter-Medium.ttf
	fontMedium []byte
	//go:embed assets/fonts/Inter-SemiBold.ttf
	fontSemiBold []byte
	//go:embed assets/fonts/NotoEmoji.ttf
	fontEmoji []byte
)

func loadFonts() []font.FontFace {
	var faces []font.FontFace
	for _, b := range [][]byte{fontRegular, fontMedium, fontSemiBold} {
		if fs, err := opentype.ParseCollection(b); err == nil {
			faces = append(faces, fs...)
		}
	}
	// Register the emoji face at each weight we use, otherwise medium/semibold
	// text finds no fallback and shows boxes.
	if fs, err := opentype.ParseCollection(fontEmoji); err == nil && len(fs) > 0 {
		for _, w := range []font.Weight{font.Normal, font.Medium, font.SemiBold} {
			f := fs[0]
			f.Font.Weight = w
			faces = append(faces, f)
		}
	}
	return faces
}

// ---------- image cache ----------

type imgEntry struct {
	op                  paint.ImageOp
	size                image.Point
	ok, failed, loading bool
	used                int
	bytes               int
}

// imgCache decodes images off the UI thread and keeps a bounded number of them.
type imgCache struct {
	mu     sync.Mutex
	m      map[string]*imgEntry
	frame  int
	limit  int // max entries
	budget int // max decoded bytes
	total  int
	inv    func()
}

func (c *imgCache) get(key string, load func() (image.Image, error)) imgEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.m[key]
	if e == nil {
		e = &imgEntry{loading: true}
		c.m[key] = e
		go func() {
			img, err := load()
			c.mu.Lock()
			if err != nil || img == nil {
				e.failed = true
			} else {
				e.op = paint.NewImageOp(img)
				e.size = img.Bounds().Size()
				e.bytes = e.size.X * e.size.Y * 4
				e.ok = true
				if c.m[key] == e {
					c.total += e.bytes
				}
			}
			e.loading = false
			if c.total > c.budget {
				c.evict()
			}
			c.mu.Unlock()
			c.inv()
		}()
		if len(c.m) > c.limit {
			c.evict()
		}
	}
	e.used = c.frame
	return *e
}

func (c *imgCache) evict() {
	for len(c.m) > c.limit*3/4 || c.total > c.budget*3/4 {
		oldest, ok := "", false
		for k, e := range c.m {
			// keep anything drawn in the last few frames: evicting a visible image
			// makes it reload, which redraws, which evicts again
			if e.loading || c.frame-e.used <= 3 {
				continue
			}
			if !ok || e.used < c.m[oldest].used {
				oldest, ok = k, true
			}
		}
		if !ok {
			return
		}
		c.total -= c.m[oldest].bytes
		delete(c.m, oldest)
	}
}

// ---------- UI state ----------

type UI struct {
	th       *material.Theme
	chatList widget.List
	msgList  widget.List
	search   widget.Editor
	composer widget.Editor
	attachBt widget.Clickable
	chipX    []widget.Clickable

	rowClicks map[string]*widget.Clickable
	mediaBt   map[string]*widget.Clickable
	saveBt    map[string]*widget.Clickable
	sels      map[string]*widget.Selectable
	rich      map[string]*richtext.InteractiveText

	lb                          *Msg // image open in the viewer
	lbBack, lbSave, lbOpen, lbX widget.Clickable

	imgs      *imgCache
	picking   atomic.Bool
	pasted    chan string // text read from the clipboard, inserted on the UI goroutine
	shownChat string
	qrCode    string
	qrOp      paint.ImageOp
}

func newUI(a *App) *UI {
	th := material.NewTheme()
	faces := loadFonts()
	th.Shaper = text.NewShaper(text.NoSystemFonts(), text.WithCollection(faces))
	th.Face = "Inter"
	th.Palette = material.Palette{Bg: colBg, Fg: colText, ContrastBg: colAccent, ContrastFg: colWhite}
	th.TextSize = 13

	u := &UI{th: th, rowClicks: map[string]*widget.Clickable{}, mediaBt: map[string]*widget.Clickable{},
		saveBt: map[string]*widget.Clickable{}, sels: map[string]*widget.Selectable{},
		rich: map[string]*richtext.InteractiveText{},
		imgs: &imgCache{m: map[string]*imgEntry{}, limit: 400, budget: 24 << 20, inv: a.invalidate}}
	u.chatList.Axis = layout.Vertical
	u.msgList.Axis = layout.Vertical
	u.msgList.ScrollToEnd = true
	u.search.SingleLine = true
	u.composer.Submit = true
	u.pasted = make(chan string, 4)
	return u
}

func clickable(m map[string]*widget.Clickable, k string) *widget.Clickable {
	c := m[k]
	if c == nil {
		c = new(widget.Clickable)
		m[k] = c
	}
	return c
}

// ---------- drawing helpers ----------

func fillRR(gtx C, sz image.Point, col color.NRGBA, radius unit.Dp) {
	defer clip.UniformRRect(image.Rectangle{Max: sz}, gtx.Dp(radius)).Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, col)
}

func withBg(gtx C, col color.NRGBA, radius unit.Dp, w layout.Widget) D {
	return layout.Background{}.Layout(gtx, func(gtx C) D {
		fillRR(gtx, gtx.Constraints.Min, col, radius)
		return D{Size: gtx.Constraints.Min}
	}, w)
}

// surface draws a rounded box with a hairline border.
func surface(gtx C, bg, line color.NRGBA, radius unit.Dp, w layout.Widget) D {
	return widget.Border{Color: line, CornerRadius: radius, Width: 1}.Layout(gtx, func(gtx C) D {
		return withBg(gtx, bg, radius, w)
	})
}

func hline(gtx C) D {
	sz := image.Pt(gtx.Constraints.Max.X, gtx.Dp(1))
	defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, colBorder)
	return D{Size: sz}
}

func vline(gtx C) D {
	sz := image.Pt(gtx.Dp(1), gtx.Constraints.Max.Y)
	defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, colBorder)
	return D{Size: sz}
}

func dot(gtx C, col color.NRGBA, d unit.Dp) D {
	s := gtx.Dp(d)
	sz := image.Pt(s, s)
	defer clip.Ellipse{Max: sz}.Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, col)
	return D{Size: sz}
}

func (u *UI) label(size unit.Sp, txt string, col color.NRGBA, weight font.Weight, maxLines int) material.LabelStyle {
	l := material.Label(u.th, size, txt)
	l.Color = col
	l.Font.Weight = weight
	l.MaxLines = maxLines
	return l
}

// iconButton is a small square hit area with an icon; hover shows a soft background.
func (u *UI) iconButton(gtx C, cl *widget.Clickable, ic iconFn, size unit.Dp, col color.NRGBA, hoverBg color.NRGBA) D {
	return cl.Layout(gtx, func(gtx C) D {
		s := gtx.Dp(size)
		sz := image.Pt(s, s)
		if cl.Hovered() {
			fillRR(gtx, sz, hoverBg, 6)
		}
		gtx.Constraints = layout.Exact(sz)
		return layout.Center.Layout(gtx, func(gtx C) D { return strokeIcon(gtx, size*0.62, col, ic) })
	})
}

// column stacks children vertically at their natural width.
func column(gtx C, gap int, children ...layout.Widget) D {
	gtx.Constraints.Min = image.Point{}
	type rec struct {
		call op.CallOp
		dims D
	}
	recs := make([]rec, 0, len(children))
	w := 0
	for _, ch := range children {
		m := op.Record(gtx.Ops)
		d := ch(gtx)
		recs = append(recs, rec{m.Stop(), d})
		w = max(w, d.Size.X)
	}
	y := 0
	for i, r := range recs {
		t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
		r.call.Add(gtx.Ops)
		t.Pop()
		y += r.dims.Size.Y
		if i < len(recs)-1 {
			y += gap
		}
	}
	return D{Size: image.Pt(w, y)}
}

func initials(name string) string {
	var out []rune
	for _, w := range strings.Fields(name) {
		r, _ := utf8.DecodeRuneInString(w)
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			out = append(out, unicode.ToUpper(r))
		}
		if len(out) == 2 {
			break
		}
	}
	if len(out) == 0 {
		return "#"
	}
	return string(out)
}

// ---------- time & size formatting ----------

var months = [...]string{"Ocak", "Şubat", "Mart", "Nisan", "Mayıs", "Haziran", "Temmuz", "Ağustos", "Eylül", "Ekim", "Kasım", "Aralık"}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

func listTime(ts int64) string {
	if ts == 0 {
		return ""
	}
	t, now := time.Unix(ts, 0), time.Now()
	switch {
	case sameDay(t, now):
		return t.Format("15:04")
	case sameDay(t, now.AddDate(0, 0, -1)):
		return "Dün"
	case now.Sub(t) < 6*24*time.Hour:
		return [...]string{"Paz", "Pzt", "Sal", "Çar", "Per", "Cum", "Cmt"}[t.Weekday()]
	default:
		return t.Format("02.01.06")
	}
}

func dayLabel(t time.Time) string {
	now := time.Now()
	switch {
	case sameDay(t, now):
		return "Bugün"
	case sameDay(t, now.AddDate(0, 0, -1)):
		return "Dün"
	case t.Year() == now.Year():
		return strconv.Itoa(t.Day()) + " " + months[t.Month()-1]
	default:
		return strconv.Itoa(t.Day()) + " " + months[t.Month()-1] + " " + strconv.Itoa(t.Year())
	}
}

func humanSize(n int64) string {
	switch {
	case n <= 0:
		return ""
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.0f KB", float64(n)/1024)
	case n < 1<<30:
		return strings.Replace(fmt.Sprintf("%.1f MB", float64(n)/(1<<20)), ".", ",", 1)
	}
	return strings.Replace(fmt.Sprintf("%.1f GB", float64(n)/(1<<30)), ".", ",", 1)
}

// ---------- root ----------

func (u *UI) Layout(gtx C, a *App) D {
	u.imgs.mu.Lock()
	u.imgs.frame++
	u.imgs.mu.Unlock()
	paint.Fill(gtx.Ops, colBg)
	s := a.snapshot()

	if !s.Ready || !s.LoggedIn {
		return u.loginScreen(gtx, s)
	}

	if s.Selected != "" && a.isFocused() {
		for _, c := range s.Chats {
			if c.JID == s.Selected && c.Unread > 0 {
				go a.markRead(c.JID)
			}
		}
	}

	return layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx C) D {
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(312), gtx.Constraints.Max.Y))
					paint.FillShape(gtx.Ops, colSurface, clip.Rect{Max: gtx.Constraints.Max}.Op())
					return u.sidebar(gtx, a, s)
				}),
				layout.Rigid(vline),
				layout.Flexed(1, func(gtx C) D { return u.chatPane(gtx, a, s) }),
			)
		}),
		layout.Expanded(func(gtx C) D {
			if u.lb == nil {
				return D{}
			}
			return u.lightbox(gtx, a, s)
		}),
		layout.Expanded(func(gtx C) D {
			if s.Toast == "" {
				return D{}
			}
			return layout.S.Layout(gtx, func(gtx C) D {
				return layout.Inset{Bottom: 84}.Layout(gtx, func(gtx C) D {
					return surface(gtx, rgb(0x1A1A1F), rgb(0x2A2A31), 8, func(gtx C) D {
						return layout.Inset{Left: 14, Right: 14, Top: 8, Bottom: 8}.Layout(gtx,
							u.label(12.5, s.Toast, colText, font.Medium, 1).Layout)
					})
				})
			})
		}),
	)
}

// ---------- login ----------

func (u *UI) loginScreen(gtx C, s Snapshot) D {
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

// ---------- avatars ----------

func (u *UI) avatar(gtx C, a *App, s Snapshot, jid, name string, size unit.Dp) D {
	px := gtx.Dp(size)
	sz := image.Pt(px, px)
	online := "0"
	if s.Status == stOnline {
		online = "1"
	}
	k := fmt.Sprintf("a:%s:%d:%d:%s", jid, px, avatarVersion(jid), online)
	e := u.imgs.get(k, func() (image.Image, error) { return a.avatarImage(jid, px) })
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

// ---------- sidebar ----------

func (u *UI) sidebar(gtx C, a *App, s Snapshot) D {
	for {
		if _, ok := u.search.Update(gtx); !ok {
			break
		}
	}
	q := strings.ToLower(strings.TrimSpace(u.search.Text()))
	chats := s.Chats
	if q != "" {
		var f []Chat
		for _, c := range chats {
			if strings.Contains(strings.ToLower(c.Name), q) || strings.Contains(c.JID, q) {
				f = append(f, c)
			}
		}
		chats = f
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 16, Right: 14, Top: 12, Bottom: 10}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, u.label(13, "Sohbetler", colText, font.SemiBold, 1).Layout),
					layout.Rigid(func(gtx C) D {
						col := colAmber
						switch s.Status {
						case stOnline:
							col = colGreen
						case stOffline:
							col = colRed
						}
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx C) D { return dot(gtx, col, 6) }),
							layout.Rigid(layout.Spacer{Width: 6}.Layout),
							layout.Rigid(u.label(11, s.Status, colFaint, font.Medium, 1).Layout),
						)
					}),
				)
			})
		}),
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
			return layout.Inset{Top: 6, Bottom: 6}.Layout(gtx, func(gtx C) D {
				ls := material.List(u.th, &u.chatList)
				styleScroll(&ls)
				return ls.Layout(gtx, len(chats), func(gtx C, i int) D {
					return u.chatRow(gtx, a, s, chats[i], chats[i].JID == s.Selected)
				})
			})
		}),
	)
}

func styleScroll(ls *material.ListStyle) {
	ls.Indicator.Color = rgb(0x26262C)
	ls.Indicator.HoverColor = rgb(0x3A3A42)
	ls.Indicator.MinorWidth = 4
	ls.Indicator.CornerRadius = 2
	ls.Track.Color = color.NRGBA{}
}

func (u *UI) editor(gtx C, ed *widget.Editor, hint string) D {
	e := material.Editor(u.th, ed, hint)
	e.Color = colText
	e.HintColor = colFaint
	e.SelectionColor = rgba(0x7B82E6, 0x55)
	e.TextSize = 13
	return e.Layout(gtx)
}

func (u *UI) chatRow(gtx C, a *App, s Snapshot, c Chat, selected bool) D {
	cl := clickable(u.rowClicks, c.JID)
	if cl.Clicked(gtx) && !selected {
		a.selectChat(c.JID)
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
						layout.Rigid(func(gtx C) D { return u.avatar(gtx, a, s, c.JID, c.Name, 36) }),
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
										layout.Rigid(func(gtx C) D {
											if c.Unread == 0 {
												return D{}
											}
											return layout.Inset{Left: 8}.Layout(gtx, func(gtx C) D {
												return withBg(gtx, colAccent, 8, func(gtx C) D {
													return layout.Inset{Left: 6, Right: 6, Top: 1, Bottom: 1}.Layout(gtx,
														u.label(10.5, strconv.Itoa(c.Unread), colWhite, font.SemiBold, 1).Layout)
												})
											})
										}),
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

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// ---------- chat pane ----------

func (u *UI) chatPane(gtx C, a *App, s Snapshot) D {
	if s.Selected == "" {
		gtx.Constraints.Min = gtx.Constraints.Max
		return layout.Center.Layout(gtx, u.label(12.5, "Soldan bir sohbet seç", colFaint, font.Normal, 1).Layout)
	}
	if s.Selected != u.shownChat {
		u.shownChat = s.Selected
		u.msgList.Position = layout.Position{}
		u.composer.SetText("")
		u.sels = map[string]*widget.Selectable{}
		u.rich = map[string]*richtext.InteractiveText{}
		u.mediaBt = map[string]*widget.Clickable{}
		u.saveBt = map[string]*widget.Clickable{}
		gtx.Execute(key.FocusCmd{Tag: &u.composer})
	}
	// Ctrl+V is taken before the editor sees it: images and files become attachments.
	for {
		ev, ok := gtx.Event(key.Filter{Focus: &u.composer, Name: "V", Required: key.ModShortcut})
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			go u.paste(a)
		}
	}
	select {
	case t := <-u.pasted:
		u.composer.Insert(t)
	default:
	}
	for {
		ev, ok := u.composer.Update(gtx)
		if !ok {
			break
		}
		if sub, ok := ev.(widget.SubmitEvent); ok {
			t := strings.TrimSpace(sub.Text)
			if t != "" || len(s.Attach) > 0 {
				chat := s.Selected
				go a.sendComposed(chat, t)
			}
			u.composer.SetText("")
			u.msgList.Position = layout.Position{}
		}
	}
	if u.attachBt.Clicked(gtx) && !u.picking.Load() {
		u.picking.Store(true)
		a.mu.Lock()
		hwnd := a.hwnd
		a.mu.Unlock()
		go func() {
			defer u.picking.Store(false)
			if files := pickFiles(hwnd); len(files) > 0 {
				a.addAttachments(files)
			}
		}()
	}

	var title string
	isGroup := strings.HasSuffix(s.Selected, "@g.us")
	for _, c := range s.Chats {
		if c.JID == s.Selected {
			title = c.Name
		}
	}
	subtitle, subCol := "Grup", colFaint
	if !isGroup {
		if i := strings.IndexByte(s.Selected, '@'); i > 0 {
			subtitle = "+" + s.Selected[:i]
		}
	}
	switch pr := s.Presence; {
	case pr.Typing != "":
		subtitle, subCol = "yazıyor…", colAccent
		if who := pr.Typing[1:]; isGroup && who != "" {
			subtitle = who + " yazıyor…"
		}
	case isGroup:
	case pr.Online:
		subtitle, subCol = "çevrimiçi", colGreen
	case !pr.LastSeen.IsZero():
		subtitle = "son görülme " + lastSeen(pr.LastSeen)
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.Background{}.Layout(gtx, func(gtx C) D {
				paint.FillShape(gtx.Ops, colSurface, clip.Rect{Max: gtx.Constraints.Min}.Op())
				return D{Size: gtx.Constraints.Min}
			}, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Inset{Left: 20, Right: 20, Top: 10, Bottom: 10}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx C) D { return u.avatar(gtx, a, s, s.Selected, title, 28) }),
						layout.Rigid(layout.Spacer{Width: 10}.Layout),
						layout.Rigid(u.label(13.5, title, colText, font.SemiBold, 1).Layout),
						layout.Rigid(layout.Spacer{Width: 8}.Layout),
						layout.Flexed(1, u.label(12, subtitle, subCol, font.Normal, 1).Layout),
					)
				})
			})
		}),
		layout.Rigid(hline),
		layout.Flexed(1, func(gtx C) D { return u.messages(gtx, a, s, isGroup) }),
		layout.Rigid(func(gtx C) D { return u.composerBar(gtx, a, s) }),
	)
}

func (u *UI) paste(a *App) {
	a.mu.Lock()
	hwnd := a.hwnd
	a.mu.Unlock()
	c := readClipboard(hwnd)
	switch {
	case len(c.Files) > 0:
		a.addAttachments(c.Files)
	case len(c.PNG) > 0:
		p := uniquePath(filepath.Join(mediaDir(), "Yapıştırılan görsel "+time.Now().Format("15.04.05")+".png"))
		if err := os.WriteFile(p, c.PNG, 0o600); err != nil {
			a.showToast("Görsel yapıştırılamadı: " + err.Error())
			return
		}
		a.addAttachments([]string{p})
	case c.Text != "":
		u.pasted <- strings.ReplaceAll(c.Text, string([]byte{13, 10}), string([]byte{10}))
		a.invalidate()
	}
}

func (u *UI) composerBar(gtx C, a *App, s Snapshot) D {
	if len(u.chipX) < len(s.Attach) {
		u.chipX = make([]widget.Clickable, len(s.Attach))
	}
	for i := range s.Attach {
		if u.chipX[i].Clicked(gtx) {
			a.removeAttachment(i)
		}
	}
	return layout.Inset{Left: 16, Right: 16, Top: 4, Bottom: 14}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				if s.Err == "" {
					return D{}
				}
				return layout.Inset{Bottom: 6}.Layout(gtx, u.label(12, s.Err, colRed, font.Normal, 2).Layout)
			}),
			layout.Rigid(func(gtx C) D {
				return surface(gtx, colInput, colBorder, 8, func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx C) D {
							if len(s.Attach) == 0 {
								return D{}
							}
							return layout.Inset{Left: 8, Right: 8, Top: 8}.Layout(gtx, func(gtx C) D {
								return u.chips(gtx, s.Attach)
							})
						}),
						layout.Rigid(func(gtx C) D {
							return layout.Inset{Left: 4, Right: 12, Top: 4, Bottom: 4}.Layout(gtx, func(gtx C) D {
								return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
									layout.Rigid(func(gtx C) D {
										return u.iconButton(gtx, &u.attachBt, icPlus, 30, colMuted, colHover)
									}),
									layout.Rigid(layout.Spacer{Width: 6}.Layout),
									layout.Flexed(1, func(gtx C) D {
										return layout.Inset{Top: 6, Bottom: 6}.Layout(gtx, func(gtx C) D {
											gtx.Constraints.Max.Y = gtx.Dp(140)
											hint := "Mesaj yaz"
											if len(s.Attach) > 0 {
												hint = "Açıklama ekle (isteğe bağlı) — Enter ile gönder"
											}
											return u.editor(gtx, &u.composer, hint)
										})
									}),
								)
							})
						}),
					)
				})
			}),
		)
	})
}

func (u *UI) chips(gtx C, files []string) D {
	var kids []layout.FlexChild
	for i, f := range files {
		i, f := i, f
		if i >= 6 {
			kids = append(kids, layout.Rigid(u.label(11.5, fmt.Sprintf("+%d", len(files)-6), colMuted, font.Medium, 1).Layout))
			break
		}
		kids = append(kids, layout.Rigid(func(gtx C) D {
			return layout.Inset{Right: 6}.Layout(gtx, func(gtx C) D {
				return surface(gtx, colSel, colBorder, 6, func(gtx C) D {
					return layout.Inset{Left: 8, Right: 2, Top: 2, Bottom: 2}.Layout(gtx, func(gtx C) D {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx C) D { return strokeIcon(gtx, 13, colMuted, icFile) }),
							layout.Rigid(layout.Spacer{Width: 5}.Layout),
							layout.Rigid(func(gtx C) D {
								gtx.Constraints.Max.X = gtx.Dp(150)
								return u.label(11.5, filepath.Base(f), colSoft, font.Medium, 1).Layout(gtx)
							}),
							layout.Rigid(func(gtx C) D { return u.iconButton(gtx, &u.chipX[i], icClose, 22, colMuted, colHover) }),
						)
					})
				})
			})
		}))
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, kids...)
}

// ---------- messages ----------

type row struct {
	day    string // non-empty: a date separator
	msg    Msg
	header bool // first of a run from the same sender
}

func buildRows(msgs []Msg) []row {
	rows := make([]row, 0, len(msgs)+8)
	var prevDay time.Time
	prevSender := ""
	var prevTS int64
	for i, m := range msgs {
		t := time.Unix(m.TS, 0)
		if i == 0 || !sameDay(t, prevDay) {
			rows = append(rows, row{day: dayLabel(t)})
			prevSender = ""
		}
		k := m.Sender
		if m.FromMe {
			k = "me"
		}
		rows = append(rows, row{msg: m, header: k != prevSender || m.TS-prevTS > 600})
		prevSender, prevDay, prevTS = k, t, m.TS
	}
	return rows
}

func (u *UI) messages(gtx C, a *App, s Snapshot, isGroup bool) D {
	rows := buildRows(s.Msgs)
	if len(rows) == 0 {
		gtx.Constraints.Min = gtx.Constraints.Max
		return layout.Center.Layout(gtx, u.label(12, "Henüz mesaj yok", colFaint, font.Normal, 1).Layout)
	}
	ls := material.List(u.th, &u.msgList)
	styleScroll(&ls)
	return layout.Inset{Bottom: 10}.Layout(gtx, func(gtx C) D {
		return ls.Layout(gtx, len(rows), func(gtx C, i int) D {
			r := rows[i]
			if r.day != "" {
				return u.daySep(gtx, r.day)
			}
			return u.msgRow(gtx, a, s, r, isGroup)
		})
	})
}

func (u *UI) daySep(gtx C, day string) D {
	return layout.Inset{Top: 18, Bottom: 8, Left: 20, Right: 20}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		line := func(gtx C) D {
			return layout.Center.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Max.Y = gtx.Dp(1)
				return hline(gtx)
			})
		}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, line),
			layout.Rigid(func(gtx C) D {
				return layout.Inset{Left: 12, Right: 12}.Layout(gtx, u.label(11, day, colFaint, font.Medium, 1).Layout)
			}),
			layout.Flexed(1, line),
		)
	})
}

func msgKey(m Msg) string { return m.Chat + "/" + m.ID }

func (u *UI) msgRow(gtx C, a *App, s Snapshot, r row, isGroup bool) D {
	m := r.msg
	top := unit.Dp(2)
	if r.header {
		top = 10
	}
	return layout.Inset{Left: 20, Right: 20, Top: top}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		full := gtx.Constraints.Max.X
		showAvatar := isGroup && !m.FromMe
		maxBubble := full * 70 / 100
		if showAvatar {
			maxBubble -= gtx.Dp(36)
		}
		bubbleAndTime := func(gtx C) D {
			bubble := func(gtx C) D {
				gtx.Constraints.Min.X = 0
				gtx.Constraints.Max.X = max(maxBubble, gtx.Dp(160))
				return u.bubble(gtx, a, s, m, showAvatar && r.header)
			}
			meta := func(gtx C) D { return u.msgMeta(gtx, m) }
			if m.FromMe {
				return layout.Flex{Alignment: layout.End}.Layout(gtx,
					layout.Rigid(meta), layout.Rigid(layout.Spacer{Width: 8}.Layout), layout.Rigid(bubble))
			}
			return layout.Flex{Alignment: layout.End}.Layout(gtx,
				layout.Rigid(bubble), layout.Rigid(layout.Spacer{Width: 8}.Layout), layout.Rigid(meta))
		}
		if m.FromMe {
			return layout.E.Layout(gtx, bubbleAndTime)
		}
		if !showAvatar {
			return layout.W.Layout(gtx, bubbleAndTime)
		}
		return layout.W.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Start}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					if !r.header {
						return D{Size: image.Pt(gtx.Dp(28), 0)}
					}
					return u.avatar(gtx, a, s, m.Sender, m.SenderName, 28)
				}),
				layout.Rigid(layout.Spacer{Width: 8}.Layout),
				layout.Rigid(bubbleAndTime),
			)
		})
	})
}

func (u *UI) msgMeta(gtx C, m Msg) D {
	switch m.State {
	case stateSending:
		return u.label(10.5, "gönderiliyor", colFaint, font.Normal, 1).Layout(gtx)
	case stateFailed:
		return u.label(10.5, "gönderilemedi", colRed, font.Medium, 1).Layout(gtx)
	}
	tm := u.label(10.5, time.Unix(m.TS, 0).Format("15:04"), colFaint, font.Normal, 1)
	if !m.FromMe {
		return layout.Inset{Bottom: 2}.Layout(gtx, tm.Layout)
	}
	ic, col := icCheck, colFaint
	switch {
	case m.Ack >= 3:
		ic, col = icCheck2, colRead
	case m.Ack == 2:
		ic = icCheck2
	}
	return layout.Inset{Bottom: 2}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(tm.Layout),
			layout.Rigid(layout.Spacer{Width: 3}.Layout),
			layout.Rigid(func(gtx C) D { return strokeIcon(gtx, 15, col, ic) }),
		)
	})
}

func lastSeen(t time.Time) string {
	now := time.Now()
	switch {
	case sameDay(t, now):
		return "bugün " + t.Format("15:04")
	case sameDay(t, now.AddDate(0, 0, -1)):
		return "dün " + t.Format("15:04")
	}
	return t.Format("02.01 15:04")
}

func (u *UI) bubble(gtx C, a *App, s Snapshot, m Msg, showName bool) D {
	bg, line := colTheirs, colBorder
	if m.FromMe {
		bg, line = colMine, colMineLine
	}
	name := func(gtx C) D {
		return u.label(12, m.SenderName, hueFor(m.Sender), font.SemiBold, 1).Layout(gtx)
	}
	switch m.Kind {
	case "sticker":
		var kids []layout.Widget
		if showName {
			kids = append(kids, name)
		}
		kids = append(kids, func(gtx C) D { return u.mediaBox(gtx, a, s, m, image.Pt(gtx.Dp(132), gtx.Dp(132)), false) })
		return column(gtx, gtx.Dp(4), kids...)
	case "image", "video":
		return surface(gtx, bg, line, 10, func(gtx C) D {
			return layout.UniformInset(3).Layout(gtx, func(gtx C) D {
				box := u.mediaSize(gtx, m, gtx.Constraints.Max.X)
				var kids []layout.Widget
				if showName {
					kids = append(kids, func(gtx C) D {
						return layout.Inset{Left: 7, Top: 4}.Layout(gtx, name)
					})
				}
				kids = append(kids, func(gtx C) D { return u.mediaBox(gtx, a, s, m, box, true) })
				if m.Text != "" {
					kids = append(kids, func(gtx C) D {
						gtx.Constraints.Max.X = box.X
						return layout.Inset{Left: 7, Right: 7, Top: 2, Bottom: 4}.Layout(gtx, u.text(m))
					})
				}
				return column(gtx, gtx.Dp(4), kids...)
			})
		})
	case "doc", "audio", "voice":
		return surface(gtx, bg, line, 10, func(gtx C) D {
			return layout.Inset{Left: 8, Right: 6, Top: 7, Bottom: 7}.Layout(gtx, func(gtx C) D {
				var kids []layout.Widget
				if showName {
					kids = append(kids, func(gtx C) D { return layout.Inset{Left: 2}.Layout(gtx, name) })
				}
				kids = append(kids, func(gtx C) D { return u.fileCard(gtx, a, s, m) })
				if m.Text != "" {
					kids = append(kids, func(gtx C) D { return layout.Inset{Left: 2, Right: 4}.Layout(gtx, u.text(m)) })
				}
				return column(gtx, gtx.Dp(6), kids...)
			})
		})
	case "viewonce":
		return surface(gtx, bg, line, 10, func(gtx C) D {
			return layout.Inset{Left: 10, Right: 12, Top: 7, Bottom: 7}.Layout(gtx, func(gtx C) D {
				card := func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx C) D {
							sz := image.Pt(gtx.Dp(26), gtx.Dp(26))
							func() {
								defer clip.Ellipse{Max: sz}.Push(gtx.Ops).Pop()
								paint.Fill(gtx.Ops, colSel)
							}()
							gtx.Constraints = layout.Exact(sz)
							return layout.Center.Layout(gtx, u.label(11, "1", colSoft, font.SemiBold, 1).Layout)
						}),
						layout.Rigid(layout.Spacer{Width: 9}.Layout),
						layout.Rigid(func(gtx C) D {
							return column(gtx, gtx.Dp(1),
								u.label(12.5, "Tek gösterimlik medya", colText, font.Medium, 1).Layout,
								u.label(11, "Sadece telefonda açılabilir", colFaint, font.Normal, 1).Layout)
						}),
					)
				}
				if showName {
					return column(gtx, gtx.Dp(5), name, card)
				}
				return card(gtx)
			})
		})
	case "deleted":
		return surface(gtx, color.NRGBA{}, colBorder, 10, func(gtx C) D {
			return layout.Inset{Left: 11, Right: 11, Top: 7, Bottom: 7}.Layout(gtx, func(gtx C) D {
				l := u.label(12.5, "Bu mesaj silindi", colFaint, font.Normal, 1)
				l.Font.Style = font.Italic
				return l.Layout(gtx)
			})
		})
	}
	return surface(gtx, bg, line, 10, func(gtx C) D {
		return layout.Inset{Left: 11, Right: 11, Top: 7, Bottom: 8}.Layout(gtx, func(gtx C) D {
			if showName {
				return column(gtx, gtx.Dp(2), name, u.text(m))
			}
			return u.text(m)(gtx)
		})
	})
}

// text is the message body: selectable (copyable), or with clickable links when it has any.
func (u *UI) text(m Msg) layout.Widget {
	return func(gtx C) D {
		k := msgKey(m)
		if parts := splitLinks(m.Text); parts != nil {
			st := u.rich[k]
			if st == nil {
				st = new(richtext.InteractiveText)
				u.rich[k] = st
			}
			for {
				span, ev, ok := st.Update(gtx)
				if !ok {
					break
				}
				if ev.Type == richtext.Click {
					if url, _ := span.Get("url").(string); url != "" {
						go shellOpen(url)
					}
				}
			}
			spans := make([]richtext.SpanStyle, 0, len(parts))
			for _, p := range parts {
				sp := richtext.SpanStyle{Content: p.text, Size: 13, Color: colText, Font: font.Font{Typeface: "Inter"}}
				if p.url != "" {
					sp.Color = colAccent
					sp.Interactive = true
					sp.Set("url", p.url)
				}
				spans = append(spans, sp)
			}
			ts := richtext.Text(st, u.th.Shaper, spans...)
			ts.LineHeightScale = 1.3
			return ts.Layout(gtx)
		}
		sel := u.sels[k]
		if sel == nil {
			sel = new(widget.Selectable)
			u.sels[k] = sel
		}
		l := u.label(13, m.Text, colText, font.Normal, 0)
		l.State = sel
		l.SelectionColor = rgba(0x7B82E6, 0x66)
		l.LineHeightScale = 1.3
		return l.Layout(gtx)
	}
}

// mediaSize picks a display box from the image's aspect ratio, capped in both directions.
func (u *UI) mediaSize(gtx C, m Msg, maxW int) image.Point {
	w, h := m.W, m.H
	if (w <= 0 || h <= 0) && len(m.Thumb) > 0 {
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(m.Thumb)); err == nil {
			w, h = cfg.Width, cfg.Height
		}
	}
	if w <= 0 || h <= 0 {
		w, h = 4, 3
	}
	bw := min(gtx.Dp(300), maxW)
	bh := bw * h / w
	if lim := gtx.Dp(340); bh > lim {
		bh = lim
		bw = max(bh*w/h, gtx.Dp(120))
	}
	return image.Pt(bw, max(bh, gtx.Dp(60)))
}

func (u *UI) mediaBox(gtx C, a *App, s Snapshot, m Msg, box image.Point, rounded bool) D {
	k := msgKey(m)
	open := clickable(u.mediaBt, k)
	save := clickable(u.saveBt, k)
	if open.Clicked(gtx) {
		if m.Kind == "image" {
			mm := m
			u.lb = &mm
		} else if m.Kind == "video" {
			go a.openMedia(m)
		}
	}
	if save.Clicked(gtx) {
		go a.saveMedia(m)
	}
	// full-resolution image for photos and stickers; videos only have their thumbnail
	var full imgEntry
	if m.Kind != "video" {
		full = u.imgs.get(fmt.Sprintf("m:%s:%d", k, box.X), func() (image.Image, error) {
			p, err := a.ensureLocal(m)
			if err != nil {
				return nil, err
			}
			img, err := decodeFile(p)
			if err != nil {
				return nil, err
			}
			return fitScale(img, box), nil
		})
	}
	var thumb imgEntry
	if !full.ok && len(m.Thumb) > 0 {
		thumb = u.imgs.get("t:"+k, func() (image.Image, error) {
			img, _, err := image.Decode(bytes.NewReader(m.Thumb))
			return img, err
		})
	}

	return layout.Stack{Alignment: layout.NE}.Layout(gtx,
		layout.Stacked(func(gtx C) D {
			return open.Layout(gtx, func(gtx C) D {
				gtx.Constraints = layout.Exact(box)
				r := gtx.Dp(8)
				if !rounded {
					r = 0
				}
				defer clip.UniformRRect(image.Rectangle{Max: box}, r).Push(gtx.Ops).Pop()
				switch {
				case full.ok:
					widget.Image{Src: full.op, Fit: widget.Contain, Position: layout.Center}.Layout(gtx)
				case thumb.ok:
					widget.Image{Src: thumb.op, Fit: widget.Cover, Position: layout.Center}.Layout(gtx)
				case m.Kind != "sticker":
					paint.Fill(gtx.Ops, colInput)
				}
				if m.Kind == "sticker" && !full.ok && !thumb.ok {
					layout.Center.Layout(gtx, u.label(11.5, "Çıkartma", colFaint, font.Normal, 1).Layout)
				}
				if m.Kind == "video" {
					layout.Center.Layout(gtx, func(gtx C) D {
						sz := image.Pt(gtx.Dp(44), gtx.Dp(44))
						func() {
							defer clip.Ellipse{Max: sz}.Push(gtx.Ops).Pop()
							paint.Fill(gtx.Ops, rgba(0x000000, 0x99))
						}()
						gtx.Constraints = layout.Exact(sz)
						return layout.Center.Layout(gtx, func(gtx C) D { return fillIcon(gtx, 22, colWhite, icPlay) })
					})
				}
				if s.Busy[k] || (full.loading && m.Kind == "image") {
					layout.S.Layout(gtx, func(gtx C) D {
						return layout.UniformInset(8).Layout(gtx, func(gtx C) D {
							return withBg(gtx, rgba(0x000000, 0xA0), 6, func(gtx C) D {
								return layout.Inset{Left: 8, Right: 8, Top: 3, Bottom: 3}.Layout(gtx,
									u.label(11, "İndiriliyor…", colWhite, font.Medium, 1).Layout)
							})
						})
					})
				}
				return D{Size: box}
			})
		}),
		layout.Stacked(func(gtx C) D {
			if !open.Hovered() && !save.Hovered() {
				return D{}
			}
			return layout.UniformInset(6).Layout(gtx, func(gtx C) D {
				return save.Layout(gtx, func(gtx C) D {
					sz := image.Pt(gtx.Dp(28), gtx.Dp(28))
					fillRR(gtx, sz, rgba(0x000000, 0xA6), 6)
					gtx.Constraints = layout.Exact(sz)
					return layout.Center.Layout(gtx, func(gtx C) D { return strokeIcon(gtx, 17, colWhite, icDownload) })
				})
			})
		}),
	)
}

func (u *UI) fileCard(gtx C, a *App, s Snapshot, m Msg) D {
	k := msgKey(m)
	open := clickable(u.mediaBt, k)
	save := clickable(u.saveBt, k)
	if open.Clicked(gtx) {
		go a.openMedia(m)
	}
	if save.Clicked(gtx) {
		go a.saveMedia(m)
	}
	title, ic := m.FileName, icFile
	var sub []string
	switch m.Kind {
	case "voice", "audio":
		title, ic = kindLabel[m.Kind], icPlay
		if m.W > 0 {
			sub = append(sub, fmt.Sprintf("%d:%02d", m.W/60, m.W%60))
		}
	default:
		if e := strings.TrimPrefix(strings.ToUpper(filepath.Ext(m.FileName)), "."); e != "" {
			sub = append(sub, e)
		}
	}
	if hs := humanSize(m.Size); hs != "" {
		sub = append(sub, hs)
	}
	if s.Busy[k] {
		sub = append(sub, "indiriliyor…")
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return open.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx C) D {
						sz := image.Pt(gtx.Dp(34), gtx.Dp(34))
						bg := colSel
						if open.Hovered() {
							bg = rgb(0x26262E)
						}
						fillRR(gtx, sz, bg, 7)
						gtx.Constraints = layout.Exact(sz)
						return layout.Center.Layout(gtx, func(gtx C) D {
							if m.Kind == "doc" {
								return strokeIcon(gtx, 18, colSoft, ic)
							}
							return fillIcon(gtx, 18, colSoft, ic)
						})
					}),
					layout.Rigid(layout.Spacer{Width: 10}.Layout),
					layout.Rigid(func(gtx C) D {
						gtx.Constraints.Max.X = gtx.Dp(210)
						return column(gtx, gtx.Dp(2),
							u.label(12.5, title, colText, font.Medium, 1).Layout,
							u.label(11, strings.Join(sub, " · "), colFaint, font.Normal, 1).Layout)
					}),
				)
			})
		}),
		layout.Rigid(layout.Spacer{Width: 8}.Layout),
		layout.Rigid(func(gtx C) D { return u.iconButton(gtx, save, icDownload, 28, colMuted, colSel) }),
	)
}

// ---------- image viewer ----------

func (u *UI) lightbox(gtx C, a *App, s Snapshot) D {
	m := *u.lb
	if u.lbBack.Clicked(gtx) || u.lbX.Clicked(gtx) {
		u.lb = nil
		return D{}
	}
	if u.lbSave.Clicked(gtx) {
		go a.saveMedia(m)
	}
	if u.lbOpen.Clicked(gtx) {
		go a.openMedia(m)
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
		paint.FillShape(gtx.Ops, rgba(0x050506, 0xEB), clip.Rect{Max: full}.Op())
		return D{Size: full}
	})
	pad := gtx.Dp(56)
	area := image.Pt(full.X-2*pad, full.Y-2*pad)
	// decode at the viewer's size, rounded so window resizes don't re-decode every frame
	step := gtx.Dp(160)
	area = image.Pt(max1(area.X/step*step), max1(area.Y/step*step))
	k := msgKey(m)
	e := u.imgs.get(fmt.Sprintf("l:%s:%dx%d", k, area.X, area.Y), func() (image.Image, error) {
		p, err := a.ensureLocal(m)
		if err != nil {
			return nil, err
		}
		img, err := decodeFile(p)
		if err != nil {
			return nil, err
		}
		return fitScale(img, area), nil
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
			return surface(gtx, rgb(0x17171B), colBorder, 8, func(gtx C) D {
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
