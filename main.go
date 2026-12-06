package main

import (
	"os"
	"path/filepath"
	"runtime/debug"

	"gioui.org/app"
	"gioui.org/op"
	"gioui.org/unit"
)

func main() {
	// Small, steady heap: collect more often and give memory back promptly.
	debug.SetGCPercent(50)
	debug.SetMemoryLimit(96 << 20)

	if f, err := os.OpenFile(filepath.Join(dataDir(), "log.txt"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		logFile = f
	}
	a := newApp()
	go func() {
		w := new(app.Window)
		w.Option(app.Title("wa-lite"), app.Size(unit.Dp(1100), unit.Dp(720)), app.MinSize(unit.Dp(760), unit.Dp(480)))
		a.w = w
		go a.start()
		run(w, a)
		a.shutdown()
		os.Exit(0)
	}()
	app.Main()
}

func run(w *app.Window, a *App) {
	ui := newUI(a)
	var ops op.Ops
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			return
		case app.Win32ViewEvent:
			if e.HWND != 0 {
				styleTitleBar(e.HWND, colorref(hexSurface), colorref(hexMuted), colorref(hexBorder))
				setWindowIcon(e.HWND)
				a.set(func() { a.hwnd = e.HWND })
			}
		case app.ConfigEvent:
			if e.Config.Focused != a.isFocused() {
				a.set(func() { a.focused = e.Config.Focused })
				go a.updateAvailability()
			}
		case app.FrameEvent:
			frames.Add(1)
			gtx := app.NewContext(&ops, e)
			ui.Layout(gtx, a)
			e.Frame(gtx.Ops)
		}
	}
}

func (a *App) isFocused() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.focused
}
