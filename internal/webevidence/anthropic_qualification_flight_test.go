package webevidence

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

const qualificationFlightSuccess = `{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"server_tool_use","id":"srvtoolu_1","name":"web_search","input":{"query":"release"}},{"type":"web_search_tool_result","tool_use_id":"srvtoolu_1","content":[{"type":"web_search_result","url":"https://docs.example.com/release","title":"Release"}]}]}`

func TestAnthropicQualificationConcurrentColdBinding(t *testing.T) {
	for _, mode := range []string{"success", "http429", "leader canceled", "waiter canceled"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start, release := make(chan struct{}), make(chan struct{})
				var requests atomic.Int32
				client := responsesSearchTestClient(t, func(r *http.Request) (*http.Response, error) {
					if requests.Add(1) == 1 {
						close(start)
					}
					select {
					case <-release:
					case <-r.Context().Done():
						return nil, r.Context().Err()
					}
					if mode == "http429" {
						return webResponse(http.StatusTooManyRequests, http.Header{"Content-Type": {"application/json"}}, `{"error":{"type":"rate_limit_error"}}`), nil
					}
					return webResponse(http.StatusOK, http.Header{"Content-Type": {"application/json"}}, qualificationFlightSuccess), nil
				})
				p, err := NewAnthropicSearchProvider(client, "https://api.vendor.com/v1", "qualification-fixture", "model", newResponsesSearchRuntimeStub("offline-fixture"))
				if err != nil {
					t.Fatal(err)
				}
				type outcome struct {
					binding string
					err     error
				}
				qualify := func(ctx context.Context, ch chan<- outcome) {
					b, e := p.Qualify(ctx, responsesSearchAuthority())
					ch <- outcome{b, e}
				}
				const followers = 7
				leader, cancelLeader := context.WithCancel(t.Context())
				defer cancelLeader()
				waiter, cancelWaiter := context.WithCancel(t.Context())
				defer cancelWaiter()
				a, b, rest := make(chan outcome, 1), make(chan outcome, 1), make(chan outcome, followers-1)
				go qualify(leader, a)
				<-start
				go qualify(waiter, b)
				for range followers - 1 {
					go qualify(t.Context(), rest)
				}
				synctest.Wait()
				inFlight := requests.Load()
				switch mode {
				case "leader canceled":
					cancelLeader()
					synctest.Wait()
				case "waiter canceled":
					cancelWaiter()
					synctest.Wait()
				}
				close(release)
				want := int32(1)
				if mode == "leader canceled" {
					want = 2
				}
				check := func(got outcome, canceled bool) {
					t.Helper()
					if canceled || mode == "http429" {
						reason := NativeSearchReasonRateLimited
						if canceled {
							reason = NativeSearchReasonTransportUnavailable
						}
						if got.err == nil || nativeSearchQualificationReason(got.err) != reason || got.binding != "" {
							t.Errorf("want %s, got %#v", reason, got)
						}
					} else if got.err != nil || got.binding == "" {
						t.Errorf("expected ready binding, got %#v", got)
					}
				}
				check(<-a, mode == "leader canceled")
				check(<-b, mode == "waiter canceled")
				for range followers - 1 {
					check(<-rest, false)
				}
				if inFlight != 1 || requests.Load() != want {
					t.Fatalf("%d simultaneous callers: %d in flight, %d total; want 1 in flight, %d total", followers+1, inFlight, requests.Load(), want)
				}
			})
		})
	}
}

func TestAnthropicQualificationWarmBindingRevalidatesProtectedShape(t *testing.T) {
	runtime := newResponsesSearchRuntimeStub("offline-fixture")
	var requests atomic.Int32
	client := responsesSearchTestClient(t, func(*http.Request) (*http.Response, error) {
		requests.Add(1)
		return webResponse(http.StatusOK, http.Header{"Content-Type": {"application/json"}}, qualificationFlightSuccess), nil
	})
	p, err := NewAnthropicSearchProvider(client, "https://api.vendor.com/v1", "qualification-fixture", "model", runtime)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Qualify(t.Context(), responsesSearchAuthority()); err != nil {
		t.Fatal(err)
	}
	// The same binding can reject local customization; observation is not
	// permission to omit the per-caller check.
	runtime.apply = func(string, http.Header, map[string]any) error { return errors.New("fixture configuration drift") }
	binding, err := p.Qualify(t.Context(), responsesSearchAuthority())
	snapshot := p.QualificationSnapshot(t.Context(), responsesSearchAuthority())
	if binding != "" || err == nil || nativeSearchQualificationReason(err) != NativeSearchReasonRuntimeInvalid ||
		snapshot.Status != SearchQualificationUnavailable || requests.Load() != 1 {
		t.Fatalf("binding=%q err=%v snapshot=%+v requests=%d", binding, err, snapshot, requests.Load())
	}
}
