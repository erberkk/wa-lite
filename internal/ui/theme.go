// Package ui draws wa-lite with Gio: a sidebar of chats, the open chat and a
// composer. It reads app.Snapshot every frame and calls app.App for actions.
package ui

import (
	"image/color"

	"gioui.org/font"
	"gioui.org/font/opentype"
	"gioui.org/text"
	"gioui.org/widget/material"

	"wa-lite/assets"
)

func rgb(c uint32) color.NRGBA {
	return color.NRGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 0xff}
}

func rgba(c uint32, a uint8) color.NRGBA {
	n := rgb(c)
	n.A = a
	return n
}

// Palette. Caption, sidebar and chat header share one surface so the native
// title bar blends into the window.
const (
	HexSurface = 0x101013
	HexBorder  = 0x1F1F24
	HexMuted   = 0x8E9099
)

var (
	colSurface  = rgb(HexSurface)
	colBg       = rgb(0x0A0A0C)
	colBorder   = rgb(HexBorder)
	colHover    = rgb(0x17171B)
	colSel      = rgb(0x1D1D23)
	colInput    = rgb(0x141418)
	colText     = rgb(0xEDEDEF)
	colSoft     = rgb(0xB9BBC4)
	colMuted    = rgb(HexMuted)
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
	colSelText  = rgba(0x7B82E6, 0x66)
)

// avatarHues colour people without a picture: muted, distinct.
var avatarHues = []color.NRGBA{
	rgb(0x5E6AD2), rgb(0x3E9B73), rgb(0xB7862E), rgb(0xC2484D), rgb(0x8B55C4),
	rgb(0x2F8FC6), rgb(0xC25A8A), rgb(0x5A8F3A), rgb(0xC46A2E), rgb(0x4A7FA8),
}

// hueFor picks a stable colour for a key (FNV-1a).
func hueFor(key string) color.NRGBA {
	var h uint32 = 2166136261
	for i := 0; i < len(key); i++ {
		h ^= uint32(key[i])
		h *= 16777619
	}
	return avatarHues[h%uint32(len(avatarHues))]
}

func newTheme() *material.Theme {
	th := material.NewTheme()
	th.Shaper = text.NewShaper(text.NoSystemFonts(), text.WithCollection(fonts()))
	th.Face = "Inter"
	th.Palette = material.Palette{Bg: colBg, Fg: colText, ContrastBg: colAccent, ContrastFg: colWhite}
	th.TextSize = 13
	return th
}

func fonts() []font.FontFace {
	var faces []font.FontFace
	for _, b := range [][]byte{assets.InterRegular, assets.InterMedium, assets.InterSemiBold} {
		if fs, err := opentype.ParseCollection(b); err == nil {
			faces = append(faces, fs...)
		}
	}
	// Register the emoji face at every weight in use; otherwise medium and
	// semibold text finds no fallback and draws boxes.
	if fs, err := opentype.ParseCollection(assets.NotoEmoji); err == nil && len(fs) > 0 {
		for _, w := range []font.Weight{font.Normal, font.Medium, font.SemiBold} {
			f := fs[0]
			f.Font.Weight = w
			faces = append(faces, f)
		}
	}
	return faces
}
