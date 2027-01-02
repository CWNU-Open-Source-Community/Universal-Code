//go:build windows && desktop && wv2runtime.error

package main

import "testing"

type testCompactWindow struct {
	windowPlacement
	minimum                     [2]int
	disabled, missing, noBounds bool
	refuse, clamp, recovered    bool
	moves                       int
	maxChanges                  []bool
}

func newTestCompactWindow() *testCompactWindow {
	return &testCompactWindow{
		windowPlacement: windowPlacement{
			bounds:  windowBounds{160, 120, 1220, 804},
			display: windowDisplay{1, 96, windowBounds{0, 0, 1600, 1000}},
		},
		minimum: [2]int{480, 600},
	}
}

func (w *testCompactWindow) canFold() bool     { return !w.disabled }
func (w *testCompactWindow) isMaximised() bool { return w.maximised }
func (w *testCompactWindow) maximise(on bool) {
	w.maximised = on
	w.maxChanges = append(w.maxChanges, on)
}
func (w *testCompactWindow) bounds() (windowBounds, bool) {
	return w.windowPlacement.bounds, !w.noBounds
}
func (w *testCompactWindow) display() (windowDisplay, bool) {
	return w.windowPlacement.display, !w.missing
}
func (w *testCompactWindow) isPinned() bool               { return w.pinned }
func (w *testCompactWindow) setMinimum(width, height int) { w.minimum = [2]int{width, height} }
func (w *testCompactWindow) move(b windowBounds, pin bool) bool {
	w.moves++
	if w.refuse {
		return false
	}
	w.pinned = pin
	if !w.clamp {
		w.windowPlacement.bounds = b
	}
	return true
}
func (w *testCompactWindow) recover(p windowPlacement) {
	w.recovered = true
	w.pinned, w.windowPlacement.bounds = p.pinned, p.bounds
}

func TestWindowCompactOrdersLateAndRepeatedRequests(t *testing.T) {
	for _, maximised := range []bool{true, false} {
		for _, pinned := range []bool{true, false} {
			var state compactWindowState
			w := newTestCompactWindow()
			w.maximised, w.pinned = maximised, pinned
			original := w.windowPlacement
			for _, invalid := range []string{"", "invalid", "-1", "0", "18446744073709551616"} {
				state.apply(w, invalid, true)
			}
			state.apply(w, "2", false)
			state.apply(w, "1", true)
			if w.moves != 0 || state.normal != nil {
				t.Fatal("a late fold undid the newer restore")
			}
			state.apply(w, "3", true)
			state.apply(w, "3", false)
			state.apply(w, "5", true)
			state.apply(w, "4", false)
			if w.moves != 1 || !w.pinned || w.maximised || w.minimum != [2]int{84, 344} ||
				w.windowPlacement.bounds != (windowBounds{160, 120, 84, 344}) {
				t.Fatalf("unexpected compact window: %+v", w)
			}
			state.apply(w, "6", false)
			state.apply(w, "3", true)
			if w.windowPlacement != original || w.moves != 2 || w.minimum != [2]int{480, 600} || state.normal != nil {
				t.Fatalf("normal placement was lost: %+v", w)
			}
			if maximised && (len(w.maxChanges) != 2 || w.maxChanges[0] || !w.maxChanges[1]) {
				t.Fatalf("maximisation changes: %v", w.maxChanges)
			}
		}
	}
}

func TestWindowCompactRestoresOnCurrentDisplay(t *testing.T) {
	for _, test := range []struct {
		name    string
		display windowDisplay
		want    windowBounds
	}{
		{"negative origin and 150 percent", windowDisplay{2, 144, windowBounds{-2400, 20, 2400, 1500}},
			windowBounds{-2115, 167, 1830, 1206}},
		{"smaller work area", windowDisplay{2, 96, windowBounds{1600, 80, 1024, 700}},
			windowBounds{1600, 80, 1024, 700}},
		{"minimum taller than display", windowDisplay{2, 96, windowBounds{0, -540, 960, 540}},
			windowBounds{0, -540, 960, 600}},
		{"taskbar moved", windowDisplay{1, 96, windowBounds{0, 0, 1300, 864}},
			windowBounds{80, 60, 1220, 804}},
		{"DPI changed", windowDisplay{1, 120, windowBounds{0, 0, 1920, 1080}},
			windowBounds{197, 37, 1525, 1005}},
		{"fractional minimum", windowDisplay{2, 115, windowBounds{0, 0, 1400, 718}},
			windowBounds{0, 0, 1400, 719}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var state compactWindowState
			w := newTestCompactWindow()
			state.apply(w, "1", true)
			w.windowPlacement.display = test.display
			state.apply(w, "2", false)
			if b, _ := w.bounds(); b != test.want || w.pinned {
				t.Fatalf("restored %+v, want %+v, pinned %t", b, test.want, w.pinned)
			}
		})
	}
}

type unpluggedDisplayWindow struct {
	*testCompactWindow
	loseOnRestore bool
}

func (w *unpluggedDisplayWindow) move(b windowBounds, pin bool) bool {
	moved := w.testCompactWindow.move(b, pin)
	if w.loseOnRestore {
		w.loseOnRestore = false
		w.windowPlacement.display = windowDisplay{3, 96, windowBounds{0, 32, 1280, 688}}
	}
	return moved
}

func TestWindowCompactDisplayDisappearsDuringRestore(t *testing.T) {
	var state compactWindowState
	w := &unpluggedDisplayWindow{testCompactWindow: newTestCompactWindow()}
	state.apply(w, "1", true)
	w.windowPlacement.display = windowDisplay{2, 144, windowBounds{-1920, 0, 1920, 1080}}
	w.loseOnRestore = true
	state.apply(w, "2", false)
	b, _ := w.bounds()
	if b != (windowBounds{30, 32, 1220, 688}) || w.moves != 3 || w.pinned || w.recovered {
		t.Fatalf("expected one retry on the remaining display: bounds=%+v, host=%+v", b, w.testCompactWindow)
	}
}

func TestWindowCompactHostRecoveryFitsCurrentWorkArea(t *testing.T) {
	p := newTestCompactWindow().windowPlacement
	for _, test := range []struct {
		dpi, width, height int
		wantW, wantH       int
		center             bool
	}{
		{96, 1024, 700, 1024, 700, true},
		{120, 1366, 736, 1092, 600, false},
		{115, 1400, 718, 1168, 601, false},
		{144, 1920, 1440, 1220, 804, true},
	} {
		d := windowDisplay{2, test.dpi, windowBounds{-1920, 32, test.width, test.height}}
		width, height, center := p.recoverySize(d)
		if width != test.wantW || height != test.wantH || center != test.center {
			t.Fatalf("recovery on %+v: %dx%d, center %t", d, width, height, center)
		}
	}
}

func TestWindowCompactKeepsSizeOnRepeatedDisplayChanges(t *testing.T) {
	for _, dpi := range []int{115, 120, 144} {
		w := newTestCompactWindow()
		w.windowPlacement.bounds = windowBounds{120, 80, 1223, 803}
		original := w.windowPlacement
		other := windowDisplay{2, dpi, windowBounds{-2400, 0, 2400, 1500}}
		for range 20 {
			w.windowPlacement.bounds = w.restoredOn(other)
			w.windowPlacement.display = other
			w.windowPlacement.bounds = w.restoredOn(original.display)
			w.windowPlacement.display = original.display
		}
		if b, _ := w.bounds(); b.width != original.bounds.width || b.height != original.bounds.height {
			t.Errorf("96 to %d DPI and back: %+v", dpi, b)
		}
	}
}

func TestWindowCompactUndoesPartialChanges(t *testing.T) {
	for _, scenario := range []string{"unavailable", "missing monitor", "no bounds", "refused", "clamped", "monitor lost", "restore failed", "restore clamped"} {
		t.Run(scenario, func(t *testing.T) {
			var state compactWindowState
			w := newTestCompactWindow()
			w.maximised = true
			before := w.windowPlacement
			w.disabled, w.missing, w.noBounds = scenario == "unavailable", scenario == "missing monitor", scenario == "no bounds"
			w.refuse, w.clamp = scenario == "refused", scenario == "clamped"
			state.apply(w, "1", true)
			if scenario == "monitor lost" || scenario == "restore failed" || scenario == "restore clamped" {
				w.missing, w.refuse = scenario == "monitor lost", scenario == "restore failed"
				w.clamp = scenario == "restore clamped"
				state.apply(w, "2", false)
				if !w.recovered {
					t.Fatal("failed restore must use the host fallback")
				}
			}
			if state.normal != nil || w.windowPlacement != before || w.minimum != [2]int{480, 600} {
				t.Fatalf("failed transition changed state: %+v", w)
			}
		})
	}
}
