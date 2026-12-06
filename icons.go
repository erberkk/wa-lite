package main

import (
	"image"
	"image/color"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
)

// Thin stroked icons drawn from paths, so they stay crisp at any scale.

type iconFn func(p *clip.Path, s float32)

func pt(x, y float32) f32.Point { return f32.Pt(x, y) }

func strokeIcon(gtx layout.Context, size unit.Dp, col color.NRGBA, draw iconFn) layout.Dimensions {
	s := gtx.Dp(size)
	var p clip.Path
	p.Begin(gtx.Ops)
	draw(&p, float32(s))
	w := float32(gtx.Dp(1.5))
	paint.FillShape(gtx.Ops, col, clip.Stroke{Path: p.End(), Width: w}.Op())
	return layout.Dimensions{Size: image.Pt(s, s)}
}

func fillIcon(gtx layout.Context, size unit.Dp, col color.NRGBA, draw iconFn) layout.Dimensions {
	s := gtx.Dp(size)
	var p clip.Path
	p.Begin(gtx.Ops)
	draw(&p, float32(s))
	paint.FillShape(gtx.Ops, col, clip.Outline{Path: p.End()}.Op())
	return layout.Dimensions{Size: image.Pt(s, s)}
}

var (
	icPlus iconFn = func(p *clip.Path, s float32) {
		p.MoveTo(pt(.22*s, .5*s))
		p.LineTo(pt(.78*s, .5*s))
		p.MoveTo(pt(.5*s, .22*s))
		p.LineTo(pt(.5*s, .78*s))
	}
	icClose iconFn = func(p *clip.Path, s float32) {
		p.MoveTo(pt(.28*s, .28*s))
		p.LineTo(pt(.72*s, .72*s))
		p.MoveTo(pt(.72*s, .28*s))
		p.LineTo(pt(.28*s, .72*s))
	}
	icDownload iconFn = func(p *clip.Path, s float32) {
		p.MoveTo(pt(.5*s, .18*s))
		p.LineTo(pt(.5*s, .64*s))
		p.MoveTo(pt(.3*s, .45*s))
		p.LineTo(pt(.5*s, .65*s))
		p.LineTo(pt(.7*s, .45*s))
		p.MoveTo(pt(.2*s, .82*s))
		p.LineTo(pt(.8*s, .82*s))
	}
	icFile iconFn = func(p *clip.Path, s float32) {
		p.MoveTo(pt(.28*s, .14*s))
		p.LineTo(pt(.58*s, .14*s))
		p.LineTo(pt(.74*s, .3*s))
		p.LineTo(pt(.74*s, .86*s))
		p.LineTo(pt(.28*s, .86*s))
		p.Close()
		p.MoveTo(pt(.57*s, .15*s))
		p.LineTo(pt(.57*s, .31*s))
		p.LineTo(pt(.73*s, .31*s))
	}
	icPlay iconFn = func(p *clip.Path, s float32) {
		p.MoveTo(pt(.36*s, .26*s))
		p.LineTo(pt(.74*s, .5*s))
		p.LineTo(pt(.36*s, .74*s))
		p.Close()
	}
	icSearch iconFn = func(p *clip.Path, s float32) {
		c, r := pt(.44*s, .44*s), .24*s
		p.MoveTo(pt(c.X+r, c.Y))
		p.ArcTo(c, c, 6.2831)
		p.MoveTo(pt(.62*s, .62*s))
		p.LineTo(pt(.8*s, .8*s))
	}
	icCheck iconFn = func(p *clip.Path, s float32) {
		p.MoveTo(pt(.2*s, .54*s))
		p.LineTo(pt(.4*s, .74*s))
		p.LineTo(pt(.8*s, .3*s))
	}
	icCheck2 iconFn = func(p *clip.Path, s float32) {
		p.MoveTo(pt(.06*s, .54*s))
		p.LineTo(pt(.26*s, .74*s))
		p.LineTo(pt(.64*s, .3*s))
		p.MoveTo(pt(.44*s, .66*s))
		p.LineTo(pt(.52*s, .74*s))
		p.LineTo(pt(.92*s, .3*s))
	}
	icExternal iconFn = func(p *clip.Path, s float32) {
		p.MoveTo(pt(.44*s, .22*s))
		p.LineTo(pt(.22*s, .22*s))
		p.LineTo(pt(.22*s, .78*s))
		p.LineTo(pt(.78*s, .78*s))
		p.LineTo(pt(.78*s, .56*s))
		p.MoveTo(pt(.56*s, .22*s))
		p.LineTo(pt(.78*s, .22*s))
		p.LineTo(pt(.78*s, .44*s))
		p.MoveTo(pt(.78*s, .22*s))
		p.LineTo(pt(.48*s, .52*s))
	}
)

// avatar palette for people without a picture: muted, distinct hues
var avatarHues = []color.NRGBA{
	rgb(0x5E6AD2), rgb(0x3E9B73), rgb(0xB7862E), rgb(0xC2484D), rgb(0x8B55C4),
	rgb(0x2F8FC6), rgb(0xC25A8A), rgb(0x5A8F3A), rgb(0xC46A2E), rgb(0x4A7FA8),
}

func hueFor(key string) color.NRGBA {
	var h uint32 = 2166136261
	for i := 0; i < len(key); i++ {
		h ^= uint32(key[i])
		h *= 16777619
	}
	return avatarHues[h%uint32(len(avatarHues))]
}
