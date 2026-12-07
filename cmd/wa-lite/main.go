// Command wa-lite is a small native WhatsApp client for Windows.
package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"

	"gioui.org/app"

	core "wa-lite/internal/app"
	"wa-lite/internal/diag"
	"wa-lite/internal/platform/win32"
	"wa-lite/internal/ui"
)

func main() {
	hidden := slices.Contains(os.Args[1:], win32.TrayFlag) // started with Windows
	if !win32.SingleInstance(!hidden) {
		return
	}
	// Small, steady heap: collect more often and give memory back promptly.
	debug.SetGCPercent(50)
	debug.SetMemoryLimit(96 << 20)

	if f, err := os.OpenFile(filepath.Join(core.DataDir(), "log.txt"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		log.SetOutput(f)
	}
	log.SetFlags(log.LstdFlags)
	diag.StartProbe()
	win32.InitAutostart()

	w := new(app.Window)
	a := core.New(w.Invalidate)
	go a.Start()
	go func() {
		ui.Run(w, a, hidden)
		a.Shutdown()
		os.Exit(0)
	}()
	app.Main()
}
