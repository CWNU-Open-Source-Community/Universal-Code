//go:build windows && desktop && wv2runtime.error

package main

import (
	"context"
	"unsafe"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/desktopbrowser"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
)

const windowCompactEvent = "universal-code:window-compact"

func registerCompactWindow(ctx context.Context, ui *desktopbrowser.Dispatcher, resolve func() (uintptr, error)) {
	var state compactWindowState
	runtime.EventsOn(ctx, windowCompactEvent, func(args ...any) {
		if len(args) != 2 {
			return
		}
		id, idOK := args[0].(string)
		fold, foldOK := args[1].(bool)
		if !idOK || !foldOK {
			return
		}
		_ = ui.Post(func() {
			hwnd, err := resolve()
			if err == nil && ownsMaterialWindow(hwnd, ui.ThreadID()) {
				state.apply(nativeCompactWindow{ctx, hwnd}, id, fold)
			}
		})
	})
}

var (
	compactUser32     = windows.NewLazySystemDLL("user32.dll")
	monitorFromWindow = compactUser32.NewProc("MonitorFromWindow")
	getMonitorInfo    = compactUser32.NewProc("GetMonitorInfoW")
	getWindowDPI      = compactUser32.NewProc("GetDpiForWindow")
	getWindowRect     = compactUser32.NewProc("GetWindowRect")
	getWindowLong     = compactUser32.NewProc("GetWindowLongW")
	setWindowPos      = compactUser32.NewProc("SetWindowPos")
)

type nativeCompactWindow struct {
	ctx  context.Context
	hwnd uintptr
}

func (w nativeCompactWindow) canFold() bool {
	return !runtime.WindowIsFullscreen(w.ctx) && !runtime.WindowIsMinimised(w.ctx)
}

func (w nativeCompactWindow) isMaximised() bool { return runtime.WindowIsMaximised(w.ctx) }

func (w nativeCompactWindow) maximise(enabled bool) {
	if enabled {
		runtime.WindowMaximise(w.ctx)
	} else {
		runtime.WindowUnmaximise(w.ctx)
	}
}

func (w nativeCompactWindow) setMinimum(width, height int) {
	runtime.WindowSetMinSize(w.ctx, width, height)
}

func physicalBounds(r windows.Rect) windowBounds {
	return windowBounds{int(r.Left), int(r.Top), int(r.Right - r.Left), int(r.Bottom - r.Top)}
}

func (w nativeCompactWindow) bounds() (windowBounds, bool) {
	var rect windows.Rect
	ok, _, _ := getWindowRect.Call(w.hwnd, uintptr(unsafe.Pointer(&rect)))
	return physicalBounds(rect), ok != 0
}

func (w nativeCompactWindow) display() (windowDisplay, bool) {
	if getWindowDPI.Find() != nil {
		return windowDisplay{}, false
	}
	dpi, _, _ := getWindowDPI.Call(w.hwnd)
	const nearest = 2 // MONITOR_DEFAULTTONEAREST
	monitor, _, _ := monitorFromWindow.Call(w.hwnd, nearest)
	var info struct {
		size          uint32
		monitor, work windows.Rect
		flags         uint32
	}
	info.size = uint32(unsafe.Sizeof(info))
	ok, _, _ := getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info)))
	work := physicalBounds(info.work)
	return windowDisplay{monitor, int(dpi), work}, ok != 0 && dpi > 0 && work.width > 0 && work.height > 0
}

func (w nativeCompactWindow) isPinned() bool {
	const exStyle, topmost = ^uintptr(19), 0x8 // GWL_EXSTYLE (-20), WS_EX_TOPMOST
	style, _, _ := getWindowLong.Call(w.hwnd, exStyle)
	return style&topmost != 0
}

func (w nativeCompactWindow) move(b windowBounds, pinned bool) bool {
	// Move, size and change z-order in one call. Do not steal focus when
	// restoring after a page unload or another application gaining focus.
	const topmost, notTopmost, noActivate = ^uintptr(0), ^uintptr(1), 0x10
	order := notTopmost
	if pinned {
		order = topmost
	}
	ok, _, _ := setWindowPos.Call(w.hwnd, order, uintptr(b.x), uintptr(b.y), uintptr(b.width), uintptr(b.height), noActivate)
	return ok != 0
}

func (w nativeCompactWindow) recover(p windowPlacement) {
	// With no DPI available, leave one logical pixel for Wails rounding.
	width, height, center := desktopMinWidth, desktopMinHeight+1, false
	if d, ok := w.display(); ok {
		width, height, center = p.recoverySize(d)
	}
	runtime.WindowSetAlwaysOnTop(w.ctx, p.pinned)
	// SetPosition is relative to the current work area. Growing the dock
	// at its right edge first could put most of the window on another screen.
	runtime.WindowSetPosition(w.ctx, 0, 0)
	runtime.WindowSetSize(w.ctx, width, height)
	if center {
		runtime.WindowCenter(w.ctx)
	}
}
