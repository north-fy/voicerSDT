package main

import (
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

var getWindowDisplayAffinity = windows.NewLazySystemDLL("user32.dll").NewProc("GetWindowDisplayAffinity")

// Wails applies affinity after ShowWindow. Apply it before the first frame too,
// then verify the effective setting each time the overlay returns from the tray.
func showProtected(window *application.WebviewWindow) bool {
	protected := false
	application.InvokeSync(func() {
		hwnd := uintptr(window.NativeWindow())
		if hwnd == 0 || !w32.IsWindowsVersionAtLeast(10, 0, 19041) {
			window.Hide()
			return
		}
		// After SW_HIDE, simply setting EXCLUDEFROMCAPTURE again can report
		// success while the window still appears in a desktop copy. Force a
		// transition while hidden. Never clear affinity on a visible overlay.
		if !window.IsVisible() && !w32.SetWindowDisplayAffinity(hwnd, w32.WDA_NONE) {
			return
		}
		if !w32.SetWindowDisplayAffinity(hwnd, w32.WDA_EXCLUDEFROMCAPTURE) {
			window.Hide()
			return
		}
		window.Show()
		var affinity uint32
		ok, _, _ := getWindowDisplayAffinity.Call(hwnd, uintptr(unsafe.Pointer(&affinity)))
		protected = ok != 0 && affinity == w32.WDA_EXCLUDEFROMCAPTURE
		if !protected {
			window.Hide()
		}
	})
	return protected
}
