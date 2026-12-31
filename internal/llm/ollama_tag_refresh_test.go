package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Exercise the same catalog and explicit probe methods as the CLI without a
// model, credentials or chat call. The counter also catches implicit re-probes.
func TestOllamaTagRefreshPreservesOnlyVerifiedVersion(t *testing.T) {
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	type row map[string]any
	tests := []struct {
		name                 string
		first                any
		next                 row
		wantVision, wantJSON bool
		wantContext          int
	}{
		{"same digest", a, row{"digest": a}, true, true, 8192},
		{"equivalent digest spelling", a, row{"digest": "sha256:" + a}, true, true, 8192},
		{"changed digest", a, row{"digest": b}, false, false, 0},
		{"missing digest", a, row{}, false, false, 0},
		{"contradictory model ID", a, row{"digest": a, "model": "different"}, false, false, 0},
		{"first digest absent", nil, row{"digest": a}, false, false, 0},
		{"invalid digest", a, row{"digest": strings.Repeat("x", 64)}, false, false, 0},
		{"untyped digest", a, row{"digest": 123}, false, false, 0},
		{"two short digests", "a", row{"digest": "a"}, false, false, 0},
		{"explicit empty capabilities", a, row{"digest": a, "capabilities": []string{}}, false, true, 8192},
		{"explicit null capabilities", a, row{"digest": a, "capabilities": nil}, false, false, 8192},
		{"explicit completion only", a, row{"digest": a, "capabilities": []string{"completion"}}, false, true, 8192},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var tags, shows atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/tags":
					item := row{"name": "vision:local"}
					if tags.Add(1) == 1 {
						if tc.first != nil {
							item["digest"] = tc.first
						}
					} else {
						for k, v := range tc.next {
							item[k] = v
						}
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"models": []row{item}})
				case "/api/show":
					shows.Add(1)
					_ = json.NewEncoder(w).Encode(row{"capabilities": []string{"completion", "vision", "tools"}, "model_info": row{"test.context_length": 8192}})
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			p := newTestOllamaProvider(t, server)
			ctx := context.Background()
			const id = "vision:local"
			router := NewRouter(ModelRef{Provider: p.Name(), Model: id})
			router.RegisterProvider(p)
			if _, err := router.ListModels(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := p.ProbeModel(ctx, id); err != nil {
				t.Fatal(err)
			}
			rows, err := router.ListModels(ctx)
			if err != nil || len(rows) != 1 {
				t.Fatalf("list: %#v, %v", rows, err)
			}
			if p.SupportsVision(id) != tc.wantVision || slices.Contains(rows[0].Capabilities, "vision") != tc.wantVision ||
				p.SupportsJSONMode(id) != tc.wantJSON || p.ContextLength(id) != tc.wantContext {
				t.Errorf("refresh: capabilities=%v, vision=%v, JSON=%v, context=%d", rows[0].Capabilities, p.SupportsVision(id), p.SupportsJSONMode(id), p.ContextLength(id))
			}
			if p.SupportsTools(id) || slices.Contains(rows[0].Capabilities, "tools") {
				t.Error("unreported native tools survived a tag refresh")
			}
			if tags.Load() != 2 || shows.Load() != 1 {
				t.Errorf("requests: tags=%d show=%d", tags.Load(), shows.Load())
			}
		})
	}
}

func TestOllamaTagRefreshDropsRemovedModelAndSupersededProbe(t *testing.T) {
	const id = "vision:local"
	var listing atomic.Value
	row := func(name, digest string) string {
		return ollamaJSON(map[string]any{"models": []map[string]string{{"name": name, "digest": digest}}})
	}
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	listing.Store(row(id, a))
	probeStarted, releaseProbe := make(chan struct{}), make(chan struct{})
	var shows atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_, _ = w.Write([]byte(listing.Load().(string)))
		case "/api/show":
			if shows.Add(1) == 2 {
				close(probeStarted)
				<-releaseProbe
			}
			_, _ = w.Write([]byte(`{"capabilities":["vision"],"model_info":{"test.context_length":8192}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	p := newTestOllamaProvider(t, server)
	ctx := context.Background()
	list := func() {
		t.Helper()
		if _, err := p.ListModels(ctx); err != nil {
			t.Fatal(err)
		}
	}
	list()
	if _, err := p.ProbeModel(ctx, id); err != nil {
		t.Fatal(err)
	}
	listing.Store(row("other", a))
	list()
	if p.SupportsVision(id) || p.ContextLength(id) != 0 {
		t.Fatal("removed tag still holds probe metadata")
	}
	listing.Store(row(id, a))
	list()
	done := make(chan error, 1)
	pendingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	go func() { _, err := p.ProbeModel(pendingCtx, id); done <- err }()
	select {
	case <-probeStarted:
	case err := <-done:
		close(releaseProbe)
		t.Fatalf("probe finished before the synchronization point: %v", err)
	case <-pendingCtx.Done():
		close(releaseProbe)
		t.Fatal("probe did not reach the synchronization point")
	}
	listing.Store(row(id, b))
	_, err := p.ListModels(ctx)
	close(releaseProbe)
	if err != nil {
		t.Fatal(err)
	}
	if err = <-done; err == nil {
		t.Error("superseded probe was returned as current")
	}
	list()
	if p.SupportsVision(id) || p.ContextLength(id) != 0 {
		t.Fatal("superseded probe contaminated replacement version")
	}
}

// A repeated authoritative observation is not a retag or capability change.
// Pause a real explicit probe between two catalog requests to test the
// ordering deterministically, rather than rely on request latency.
func TestOllamaTagRefreshDuringProbe(t *testing.T) {
	const id = "vision:local"
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	type row map[string]any
	list := func(items ...row) string { return ollamaJSON(map[string]any{"models": items}) }
	withCaps := func(digest string, caps any) row {
		return row{"name": id, "digest": digest, "capabilities": caps}
	}
	initial := list(withCaps(a, []string{"completion", "vision"}))
	tests := []struct {
		name     string
		first    string
		updates  []string
		wantOK   bool
		preProbe bool
	}{
		{"identical", initial, []string{initial}, true, false},
		{"identical after earlier probe disagrees with tags", initial, []string{initial}, true, true},
		{"reordered equivalent capabilities", initial, []string{list(withCaps(a, []string{"vision", "completion"}))}, true, false},
		{"identical explicit empty array", list(withCaps(a, []string{})), []string{list(withCaps(a, []string{}))}, true, false},
		{"different version", initial, []string{list(withCaps(b, []string{"completion", "vision"}))}, false, false},
		{"changed capabilities", initial, []string{list(withCaps(a, []string{"completion"}))}, false, false},
		{"explicit null", initial, []string{list(withCaps(a, nil))}, false, false},
		{"new explicit array", list(row{"name": id, "digest": a}), []string{initial}, false, false},
		{"lost identity", initial, []string{list(row{"name": id, "capabilities": []string{"completion", "vision"}})}, false, false},
		{"unchanged unknown digest", list(withCaps("unknown", []string{"completion", "vision"})), []string{list(withCaps("unknown", []string{"completion", "vision"}))}, false, false},
		{"removed and readded", initial, []string{list(row{"name": "other", "digest": b}), initial}, false, false},
		{"capabilities change and revert", initial, []string{list(withCaps(a, []string{"completion"})), initial}, false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var listing atomic.Value
			listing.Store(tc.first)
			var tags, shows atomic.Int32
			started, release := make(chan struct{}), make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/tags":
					tags.Add(1)
					_, _ = w.Write([]byte(listing.Load().(string)))
				case "/api/show":
					if shows.Add(1) == 1 && tc.preProbe {
						_, _ = w.Write([]byte(`{"capabilities":["completion"]}`))
						return
					}
					close(started)
					select {
					case <-release:
						_, _ = w.Write([]byte(`{"capabilities":["completion","vision"],"model_info":{"test.context_length":8192}}`))
					case <-r.Context().Done():
					}
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			p := newTestOllamaProvider(t, server)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			router := NewRouter(ModelRef{Provider: p.Name(), Model: id})
			router.RegisterProvider(p)
			if _, err := router.ListModels(ctx); err != nil {
				t.Fatal(err)
			}
			wantShows := int32(1)
			if tc.preProbe {
				wantShows++
				if _, err := p.ProbeModel(ctx, id); err != nil {
					t.Fatal(err)
				}
				if p.SupportsVision(id) {
					t.Fatal("earlier show did not replace the effective capability state")
				}
			}
			type result struct {
				probe OllamaModelProbe
				err   error
			}
			done := make(chan result, 1)
			go func() { probe, err := p.ProbeModel(ctx, id); done <- result{probe, err} }()
			select {
			case <-started:
			case result := <-done:
				t.Fatalf("probe completed before synchronization: %v", result.err)
			case <-ctx.Done():
				t.Fatal("probe did not reach synchronization point")
			}
			for _, update := range tc.updates {
				listing.Store(update)
				if _, err := router.ListModels(ctx); err != nil {
					t.Fatal(err)
				}
			}
			close(release)
			select {
			case result := <-done:
				if tc.wantOK {
					if result.err != nil || !result.probe.Vision || result.probe.ContextLength != 8192 || p.ContextLength(id) != 8192 || !p.SupportsVision(id) {
						t.Errorf("identical version lost probe: %#v, %v, cached context=%d", result.probe, result.err, p.ContextLength(id))
					}
				} else {
					if result.err == nil || result.probe.Known || p.ContextLength(id) != 0 {
						t.Errorf("changed observation retained probe: %#v, %v, cached context=%d", result.probe, result.err, p.ContextLength(id))
					}
				}
			case <-ctx.Done():
				t.Fatal("probe did not finish")
			}
			if p.SupportsTools(id) || tags.Load() != int32(len(tc.updates)+1) || shows.Load() != wantShows {
				t.Errorf("unexpected capabilities or request count: tags=%d show=%d", tags.Load(), shows.Load())
			}
		})
	}
}
