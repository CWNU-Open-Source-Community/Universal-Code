package browserruntime

import (
	"context"
	"math"
)

// AgentBrowserPoint binds computer-use coordinates to the observed document
// and CSS viewport. The user and the Agent still operate the same native page.
type AgentBrowserPoint struct {
	X, Y          float64
	DocumentEpoch uint64
	Viewport      AgentBrowserViewport
}

func (r *AgentBrowserRuntime) currentViewport(ctx context.Context) (AgentBrowserViewport, error) {
	world, err := r.world(ctx)
	if err != nil {
		return AgentBrowserViewport{}, err
	}
	view, err := r.viewportInWorld(ctx, world)
	r.mu.Lock()
	preview := r.preview
	r.mu.Unlock()
	if err == nil && preview != nil && preview.fixed.Width != 0 && view != preview.fixed {
		return AgentBrowserViewport{}, ErrAgentBrowserStaleReference
	}
	return view, err
}

func (r *AgentBrowserRuntime) viewportInWorld(ctx context.Context, world int64) (AgentBrowserViewport, error) {
	var metrics struct {
		Result struct {
			Value struct{ Width, Height float64 }
		}
	}
	if err := r.call(ctx, "Runtime.callFunctionOn", map[string]any{"executionContextId": world, "functionDeclaration": agentBrowserViewportFunction, "returnByValue": true}, &metrics); err != nil {
		return AgentBrowserViewport{}, err
	}
	w, h := metrics.Result.Value.Width, metrics.Result.Value.Height
	if math.IsNaN(w) || math.IsNaN(h) || math.IsInf(w, 0) || math.IsInf(h, 0) || w < 1 || h < 1 || w > 16384 || h > 16384 {
		return AgentBrowserViewport{}, ErrBrowserRuntimeBoundary
	}
	return AgentBrowserViewport{Width: int(math.Round(w)), Height: int(math.Round(h))}, nil
}

const agentBrowserViewportFunction = `function(){return {width:innerWidth,height:innerHeight}}`

func (r *AgentBrowserRuntime) inputAtEpoch(ctx context.Context, epoch uint64, params map[string]any) error {
	return r.inputMethodAtEpoch(ctx, epoch, "Input.dispatchMouseEvent", params)
}

func (r *AgentBrowserRuntime) inputMethodAtEpoch(ctx context.Context, epoch uint64, method string, params map[string]any) error {
	if method == "Input.dispatchMouseEvent" {
		geometry, err := r.previewGeometryAtEpoch(ctx, epoch)
		if err == nil && geometry.Viewport.Width != 0 {
			err = geometry.mapMouse(params)
		}
		if err != nil {
			// A press was already dispatched if the release cannot be mapped.
			if params["type"] == "mouseReleased" {
				return r.unknown(err)
			}
			return err
		}
	}
	r.mu.Lock()
	if r.epoch != epoch {
		r.mu.Unlock()
		return ErrAgentBrowserStaleReference
	}
	op, cancel := context.WithCancel(ctx)
	r.epochCancel = cancel
	r.mu.Unlock()
	defer func() {
		cancel()
		r.mu.Lock()
		r.epochCancel = nil
		r.mu.Unlock()
	}()
	return r.input(op, method, params)
}

func (r *AgentBrowserRuntime) pointer(ctx context.Context, p AgentBrowserPoint, click bool) (AgentBrowserInteraction, error) {
	if p.DocumentEpoch == 0 || math.IsNaN(p.X) || math.IsNaN(p.Y) || math.IsInf(p.X, 0) || math.IsInf(p.Y, 0) || p.X < 0 || p.Y < 0 || p.Viewport.Width < 1 || p.Viewport.Height < 1 || p.X >= float64(p.Viewport.Width) || p.Y >= float64(p.Viewport.Height) {
		return AgentBrowserInteraction{}, ErrBrowserRuntimeBoundary
	}
	op, end, err := r.begin(ctx)
	if err != nil {
		return AgentBrowserInteraction{}, err
	}
	defer end()
	doc, err := r.document(op)
	if err != nil {
		return AgentBrowserInteraction{}, err
	}
	if doc.epoch != p.DocumentEpoch {
		return AgentBrowserInteraction{}, ErrAgentBrowserStaleReference
	}
	viewport, err := r.currentViewport(op)
	if err != nil {
		return AgentBrowserInteraction{}, err
	}
	if err = r.check(op, p.DocumentEpoch); err != nil {
		return AgentBrowserInteraction{}, err
	}
	// Only a known mismatch before the first input is safe to diagnose
	// separately. A change after mouseMoved keeps the unknown outcome.
	if viewport != p.Viewport {
		return AgentBrowserInteraction{}, ErrAgentBrowserViewportMismatch
	}
	if err = r.inputAtEpoch(op, p.DocumentEpoch, map[string]any{"type": "mouseMoved", "x": p.X, "y": p.Y}); err != nil {
		return AgentBrowserInteraction{}, err
	}
	if !click {
		return r.interaction("move"), nil
	}
	for _, kind := range []string{"mousePressed", "mouseReleased"} {
		if err = r.check(op, p.DocumentEpoch); err != nil {
			return AgentBrowserInteraction{}, r.unknown(err)
		}
		viewport, err = r.currentViewport(op)
		if err != nil || viewport != p.Viewport {
			if err == nil {
				err = ErrAgentBrowserStaleReference
			}
			return AgentBrowserInteraction{}, r.unknown(err)
		}
		if err = r.check(op, p.DocumentEpoch); err != nil {
			return AgentBrowserInteraction{}, r.unknown(err)
		}
		if err = r.inputAtEpoch(op, p.DocumentEpoch, map[string]any{"type": kind, "x": p.X, "y": p.Y, "button": "left", "clickCount": 1}); err != nil {
			return AgentBrowserInteraction{}, err
		}
	}
	return r.interaction("click"), nil
}
func (r *AgentBrowserRuntime) ClickPoint(ctx context.Context, p AgentBrowserPoint) (AgentBrowserInteraction, error) {
	return r.pointer(ctx, p, true)
}
func (r *AgentBrowserRuntime) MovePointer(ctx context.Context, p AgentBrowserPoint) (AgentBrowserInteraction, error) {
	return r.pointer(ctx, p, false)
}
