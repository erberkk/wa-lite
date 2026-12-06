package ui

import (
	"os"
	"time"

	"gioui.org/app"
	"gioui.org/op"
	"gioui.org/unit"

	"wa-lite/assets"
	core "wa-lite/internal/app"
	"wa-lite/internal/diag"
	"wa-lite/internal/platform/win32"
)

// Run opens the window and drives it until it is closed.
func Run(w *app.Window, a *core.App) {
	w.Option(app.Title("wa-lite"), app.Size(unit.Dp(1100), unit.Dp(720)), app.MinSize(unit.Dp(760), unit.Dp(480)))
	u := New(a, w.Invalidate)
	var ops op.Ops
	centered := false
	var trim *time.Timer
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			return
		case app.Win32ViewEvent:
			if e.HWND != 0 {
				win32.StyleTitleBar(e.HWND, win32.ColorRef(HexSurface), win32.ColorRef(HexMuted), win32.ColorRef(HexSurface))
				win32.SetWindowIcon(e.HWND, assets.Icon)
				a.SetWindow(e.HWND)
				go func() {
					win32.EnableFileDrop(e.HWND, a.AddAttachments)
					win32.EnableTray(e.HWND, assets.Icon, "wa-lite", func() { a.SetFocused(false) }, func() {
						a.Shutdown()
						os.Exit(0)
					})
				}()
				if !centered {
					centered = true
					win32.CenterWindow(e.HWND)
				}
			}
		case app.ConfigEvent:
			a.SetFocused(e.Config.Focused)
			if e.Config.Focused {
				if trim != nil {
					trim.Stop()
					trim = nil
				}
			} else if trim == nil {
				// in the background: shed memory once things have settled
				trim = time.AfterFunc(10*time.Second, win32.TrimMemory)
			}
		case app.FrameEvent:
			diag.Frames.Add(1)
			gtx := app.NewContext(&ops, e)
			u.Layout(gtx)
			e.Frame(gtx.Ops)
		}
	}
}
