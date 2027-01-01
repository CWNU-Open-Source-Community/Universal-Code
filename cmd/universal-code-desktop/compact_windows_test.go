//go:build windows && desktop && wv2runtime.error

package main

import (
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestWindowCompactMovesHiddenHostWithoutActivatingIt(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// Use a test-owned borderless popup. Do not show or activate a window
	// on the developer's desktop when testing the real system calls.
	class := windows.StringToUTF16Ptr("STATIC")
	const popup = 0x80000000
	hwnd, _, err := compactUser32.NewProc("CreateWindowExW").Call(0,
		uintptr(unsafe.Pointer(class)), 0, popup, 0, 0, 600, 660, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal(err)
	}
	defer compactUser32.NewProc("DestroyWindow").Call(hwnd)
	w := nativeCompactWindow{hwnd: hwnd}
	display, ok := w.display()
	if !ok {
		t.Fatal("no work area for hidden test window")
	}
	before, ok := w.bounds()
	if !ok || w.isPinned() {
		t.Fatalf("unexpected initial bounds or z-order: %+v", before)
	}
	target := display.fit(windowBounds{before.x, before.y, display.pixels(compactWidth), display.pixels(compactHeight)})
	for _, step := range []struct {
		target windowBounds
		pin    bool
	}{{target, true}, {before, false}} {
		if !w.move(step.target, step.pin) {
			t.Fatalf("cannot apply %+v", step)
		}
		got, ok := w.bounds()
		if !ok || got != step.target || w.isPinned() != step.pin {
			t.Fatalf("bounds %+v and pinned %v, want %+v", got, w.isPinned(), step)
		}
		if visible, _, _ := compactUser32.NewProc("IsWindowVisible").Call(hwnd); visible != 0 {
			t.Fatal("changing window bounds made the test host visible")
		}
	}
}
