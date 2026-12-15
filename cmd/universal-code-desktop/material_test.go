//go:build windows && desktop && wv2runtime.error

package main

import (
	"slices"
	"testing"
)

type recordingMaterialWindow struct {
	calls []string
	fail  map[string]bool
}

func (w *recordingMaterialWindow) setBackdrop(mode string) bool {
	w.calls = append(w.calls, mode)
	return !w.fail[mode]
}

func (w *recordingMaterialWindow) setAccent(enable bool) bool {
	if enable {
		return w.setBackdrop("enable-accent")
	}
	return w.setBackdrop("clear-accent")
}

func TestWindowMaterialSwitchesWithoutStackingOrReplayingStaleEvents(t *testing.T) {
	state := windowMaterialState{actual: "default"}
	window := &recordingMaterialWindow{}
	for _, step := range []struct {
		id, mode, actual string
		calls            []string
	}{
		{"1", "default", "default", nil},
		{"2", "accent", "accent", []string{"transparent", "enable-accent"}},
		{"2", "accent", "accent", nil},
		{"10", "mica-alt", "mica-alt", []string{"clear-accent", "mica-alt"}},
		{"9", "acrylic", "mica-alt", nil},
		{"11", "transparent", "transparent", []string{"transparent"}},
		{"12", "mica", "mica", []string{"mica"}},
		{"13", "acrylic", "acrylic", []string{"acrylic"}},
		{"14", "accent", "accent", []string{"transparent", "enable-accent"}},
		{"15", "default", "default", []string{"clear-accent", "default"}},
		{"16", "unknown", "unavailable", nil},
	} {
		window.calls = nil
		actual := state.apply(window, step.id, step.mode)
		if actual != step.actual || !slices.Equal(window.calls, step.calls) {
			t.Fatalf("request %s %s: got %q %v, want %q %v", step.id, step.mode,
				actual, window.calls, step.actual, step.calls)
		}
	}
}

func TestWindowMaterialFallsBackToAvailableBackdrop(t *testing.T) {
	for _, mode := range []string{"accent", "mica", "mica-alt"} {
		t.Run(mode, func(t *testing.T) {
			state := windowMaterialState{actual: "default"}
			window := &recordingMaterialWindow{fail: map[string]bool{mode: true, "enable-accent": true}}
			want := []string{mode, "acrylic"}
			if mode == "accent" {
				want = []string{"transparent", "enable-accent", "clear-accent", "acrylic"}
			}
			if got := state.apply(window, "1", mode); got != "acrylic" || !slices.Equal(window.calls, want) {
				t.Fatalf("fallback got %q %v, want acrylic %v", got, window.calls, want)
			}
			window.fail["acrylic"] = true
			if got := state.apply(window, "2", mode); got != "unavailable" {
				t.Fatalf("reported %q after all supported backdrops failed", got)
			}
		})
	}
}

func TestWindowMaterialRetriesPartialAccentCleanupBeforeNextBackdrop(t *testing.T) {
	state := windowMaterialState{actual: "default"}
	window := &recordingMaterialWindow{fail: map[string]bool{"enable-accent": true, "clear-accent": true}}
	if got := state.apply(window, "1", "accent"); got != "unavailable" || slices.Contains(window.calls, "acrylic") {
		t.Fatalf("stacked fallback over partially applied Accent: %q %v", got, window.calls)
	}
	window.calls = nil
	window.fail["clear-accent"] = false
	if got := state.apply(window, "2", "default"); got != "default" ||
		!slices.Equal(window.calls, []string{"clear-accent", "default"}) {
		t.Fatalf("retry did not restore Wails: %q %v", got, window.calls)
	}
}
