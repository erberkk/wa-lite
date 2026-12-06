package main

import (
	"embed"
	"strconv"
	"unsafe"
)

//go:embed assets/icon/icon-*.png
var iconFS embed.FS

var iconSizes = []int{16, 20, 24, 32, 40, 48, 64, 128, 256}

var (
	procCreateIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
	procPostMessageW             = user32.NewProc("PostMessageW")
	procGetDpiForWindow          = user32.NewProc("GetDpiForWindow")
)

// hiconFor builds an icon handle from the embedded PNG closest to (at least) px.
func hiconFor(px int) uintptr {
	size := iconSizes[len(iconSizes)-1]
	for _, s := range iconSizes {
		if s >= px {
			size = s
			break
		}
	}
	b, err := iconFS.ReadFile("assets/icon/icon-" + strconv.Itoa(size) + ".png")
	if err != nil {
		return 0
	}
	h, _, err := procCreateIconFromResourceEx.Call(uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 1, 0x00030000,
		uintptr(size), uintptr(size), 0)
	if h == 0 {
		logf("icon %d: %v", size, err)
	}
	return h
}

// setWindowIcon (posted, not sent: the window thread is waiting on our event loop) gives the title bar and taskbar button the app icon, sized for the monitor's DPI.
func setWindowIcon(hwnd uintptr) {
	if hwnd == 0 || user32.Load() != nil {
		return
	}
	dpi := 96
	if procGetDpiForWindow.Find() == nil {
		if d, _, _ := procGetDpiForWindow.Call(hwnd); d > 0 {
			dpi = int(d)
		}
	}
	const wmSetIcon = 0x0080
	if h := hiconFor(16 * dpi / 96); h != 0 {
		procPostMessageW.Call(hwnd, wmSetIcon, 0, h) // ICON_SMALL: title bar
	}
	if h := hiconFor(32 * dpi / 96); h != 0 {
		procPostMessageW.Call(hwnd, wmSetIcon, 1, h) // ICON_BIG: taskbar, Alt+Tab
	}
}
