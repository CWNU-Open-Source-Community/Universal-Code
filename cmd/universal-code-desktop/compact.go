//go:build windows && desktop && wv2runtime.error

package main

import "strconv"

const (
	desktopMinWidth, desktopMinHeight = 480, 600
	compactWidth, compactHeight       = 84, 344
)

// Work area and window bounds use physical pixels in virtual screen space.
// Wails' minimum size, in contrast, is expressed in logical pixels.
type windowBounds struct{ x, y, width, height int }

type windowDisplay struct {
	monitor uintptr
	dpi     int
	work    windowBounds
}

func (d windowDisplay) pixels(logical int) int { return logical * d.dpi / 96 }

// Wails rounds physical sizes down to whole logical pixels before enforcing
// the new minimum. Round the minimum up to survive the return conversion.
func (d windowDisplay) minimum(logical int) int { return (logical*d.dpi + 95) / 96 }

func (d windowDisplay) fit(b windowBounds) windowBounds {
	b.x = max(d.work.x, min(b.x, d.work.x+d.work.width-b.width))
	b.y = max(d.work.y, min(b.y, d.work.y+d.work.height-b.height))
	return b
}

type windowPlacement struct {
	bounds    windowBounds
	display   windowDisplay
	maximised bool
	pinned    bool
}

func (p windowPlacement) restoredOn(d windowDisplay) windowBounds {
	// Rounding down on every trip gradually shrinks a window moved
	// between displays with different scaling.
	scale := func(size int) int { return (size*d.dpi + p.display.dpi/2) / p.display.dpi }
	b := p.bounds
	b.width = max(d.minimum(desktopMinWidth), min(scale(b.width), d.work.width))
	b.height = max(d.minimum(desktopMinHeight), min(scale(b.height), d.work.height))
	if p.display.monitor != d.monitor || p.display.dpi != d.dpi {
		b.x = d.work.x + (d.work.width-b.width)/2
		b.y = d.work.y + (d.work.height-b.height)/2
	}
	return d.fit(b)
}

func (p windowPlacement) restore(w compactWindow) {
	// A successful move can leave the host at its compact size or on a
	// display that just disappeared. Remeasure and retry at most once.
	for range 2 {
		d, ok := w.display()
		if !ok || !w.move(p.restoredOn(d), p.pinned) {
			continue
		}
		b, measured := w.bounds()
		current, available := w.display()
		if measured && available && current.fit(b) == b &&
			b.width >= current.minimum(desktopMinWidth) && b.height >= current.minimum(desktopMinHeight) {
			return
		}
	}
	w.recover(p)
}

// The last-resort Wails path uses logical dimensions. On a smaller screen,
// centering a window taller than the work area would hide its title bar.
func (p windowPlacement) recoverySize(d windowDisplay) (width, height int, center bool) {
	width = max(desktopMinWidth, min(p.bounds.width*96/p.display.dpi, d.work.width*96/d.dpi))
	height = max(desktopMinHeight, min(p.bounds.height*96/p.display.dpi, d.work.height*96/d.dpi))
	if d.pixels(height) < d.minimum(desktopMinHeight) {
		height++
	}
	return width, height, d.pixels(width) <= d.work.width && d.pixels(height) <= d.work.height
}

type compactWindow interface {
	canFold() bool
	isMaximised() bool
	maximise(bool)
	display() (windowDisplay, bool)
	bounds() (windowBounds, bool)
	isPinned() bool
	setMinimum(width, height int)
	move(windowBounds, bool) bool
	recover(windowPlacement)
}

type compactWindowState struct {
	lastRequest uint64
	normal      *windowPlacement
}

// Wails dispatches events concurrently. Run each complete transition on
// the UI thread. Even a no-op restore must supersede an older pending fold.
func (s *compactWindowState) apply(w compactWindow, id string, fold bool) {
	seq, err := strconv.ParseUint(id, 10, 64)
	if err != nil || seq <= s.lastRequest {
		return
	}
	s.lastRequest = seq
	if fold == (s.normal != nil) {
		return
	}
	if fold {
		if !w.canFold() {
			return
		}
		maximised := w.isMaximised()
		if maximised {
			w.maximise(false)
		}
		d, available := w.display()
		b, measured := w.bounds()
		if !available || !measured || !w.canFold() || w.isMaximised() ||
			b.width < d.pixels(desktopMinWidth) || b.height < d.pixels(desktopMinHeight) {
			if maximised {
				w.maximise(true)
			}
			return
		}
		s.normal = &windowPlacement{bounds: b, display: d, maximised: maximised, pinned: w.isPinned()}
		w.setMinimum(compactWidth, compactHeight)
		target := d.fit(windowBounds{b.x, b.y, d.pixels(compactWidth), d.pixels(compactHeight)})
		if w.move(target, true) {
			if actual, ok := w.bounds(); ok && actual.width == target.width && actual.height == target.height {
				return
			}
		}
		// Windows may decline the resize. Keep the toolbar in the full
		// window, with normal constraints and no temporary topmost flag.
	}
	p := *s.normal
	s.normal = nil
	if w.isMaximised() {
		w.maximise(false)
	}
	p.restore(w)
	w.setMinimum(desktopMinWidth, desktopMinHeight)
	if p.maximised {
		w.maximise(true)
	}
}
