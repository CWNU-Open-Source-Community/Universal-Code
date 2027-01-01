//go:build windows && desktop && wv2runtime.error

package main

import (
	"context"
	"strconv"
	"sync"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/desktopbrowser"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	windowMaterialEvent   = "universal-code:window-material"
	windowMaterialApplied = "universal-code:window-material-applied"
)

func registerWindowEvents(ctx context.Context, ui *desktopbrowser.Dispatcher) {
	// Wails creates its main window before OnStartup, but may not have shown
	// it yet. Resolve the exact class, process and UI thread once. Each call
	// to sharedBrowserParent allocates a permanent Windows callback slot.
	resolve := sync.OnceValues(func() (uintptr, error) { return sharedBrowserParent(ui.ThreadID()) })
	registerCompactWindow(ctx, ui, resolve)
	state := windowMaterialState{actual: "default"}
	runtime.EventsOn(ctx, windowMaterialEvent, func(args ...any) {
		if len(args) != 2 {
			return
		}
		id, idOK := args[0].(string)
		mode, modeOK := args[1].(string)
		if !idOK || id == "" || !modeOK {
			return
		}
		// Wails dispatches each event on a separate goroutine. Keep all
		// material state and native changes on the window's UI thread.
		err := ui.Post(func() {
			hwnd, err := resolve()
			actual := "unavailable"
			if err == nil && ownsMaterialWindow(hwnd, ui.ThreadID()) {
				window := nativeMaterialWindow{hwnd: hwnd, fullscreen: runtime.WindowIsFullscreen(ctx)}
				actual = state.apply(window, id, mode)
			}
			runtime.EventsEmit(ctx, windowMaterialApplied, id, actual)
		})
		if err != nil {
			runtime.EventsEmit(ctx, windowMaterialApplied, id, "unavailable")
		}
	})
}

type materialWindow interface {
	setBackdrop(string) bool
	setAccent(bool) bool
}

type windowMaterialState struct {
	lastRequest uint64
	actual      string
	clearAccent bool
}

func (s *windowMaterialState) apply(window materialWindow, id, mode string) string {
	switch mode {
	case "default", "accent", "acrylic", "mica", "mica-alt", "transparent":
	default:
		return "unavailable"
	}
	// The renderer sends increasing decimal IDs, including across reloads.
	// An older callback or startup retry must never undo a later choice.
	if sequence, err := strconv.ParseUint(id, 10, 64); err == nil {
		if sequence <= s.lastRequest && s.lastRequest != 0 {
			return s.actual
		}
		s.lastRequest = sequence
	}
	if mode == s.actual {
		return s.actual
	}
	// The renderer already sets Wails' light/dark theme independently.
	// Restore only the material when returning to a non-glass theme.
	s.actual = s.change(window, mode)
	return s.actual
}

func (s *windowMaterialState) change(window materialWindow, mode string) string {
	if s.clearAccent {
		if !window.setAccent(false) {
			return "unavailable"
		}
		s.clearAccent = false
	}
	if mode == "accent" {
		if window.setBackdrop("transparent") {
			s.clearAccent = true
			if window.setAccent(true) {
				return "accent"
			}
			// A failed policy call may already have extended the DWM frame.
			// Retry a failed cleanup on the next change before layering anything.
			if !window.setAccent(false) {
				return "unavailable"
			}
			s.clearAccent = false
		}
	} else if window.setBackdrop(mode) {
		return mode
	}
	if (mode == "accent" || mode == "mica" || mode == "mica-alt") && window.setBackdrop("acrylic") {
		return "acrylic"
	}
	return "unavailable"
}
