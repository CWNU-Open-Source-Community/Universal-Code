package webevidence

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

// Two different user queries arrive on one cold binding. Wait until the
// second is really parked behind the first; no network, clocks or sleeps.
func TestResponsesSearchColdFlightFailureScope(t *testing.T) {
	for _, tt := range []struct {
		name         string
		cancelLeader bool
		cancelWaiter bool
		rejectRoute  bool
		rotateSecret bool
		remapModel   bool
	}{
		{name: "automatic tool choice returns a plain answer"},
		{name: "first caller canceled", cancelLeader: true},
		{name: "waiting caller canceled", cancelWaiter: true},
		{name: "route rejects both", rejectRoute: true},
		{name: "credential rotates while leader returns plain answer", rotateSecret: true},
		{name: "model changes while leader is canceled", cancelLeader: true, remapModel: true},
		{name: "retired route rejection is not shared with new binding", rejectRoute: true, rotateSecret: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				firstStarted := make(chan struct{})
				release := make(chan struct{})
				var firstRequests, secondRequests atomic.Int32
				client := responsesSearchTestClientForHost(t, "api.deepseek.com", func(r *http.Request) (*http.Response, error) {
					var body struct {
						Input string `json:"input"`
					}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						return nil, err
					}
					headers := http.Header{"Content-Type": {"application/json"}}
					switch {
					case strings.HasSuffix(body.Input, "\n\nfirst query"):
						if firstRequests.Add(1) != 1 {
							return nil, fmt.Errorf("unexpected retry of leader")
						}
						close(firstStarted)
						select {
						case <-release:
						case <-r.Context().Done():
							return nil, r.Context().Err()
						}
						if tt.rejectRoute {
							return webResponse(http.StatusTooManyRequests, headers, `{"error":{"message":"rate limited"}}`), nil
						}
						if tt.cancelWaiter {
							return webResponse(http.StatusOK, headers, successfulResponsesSearchBody()), nil
						}
						return webResponse(http.StatusOK, headers, `{"status":"completed","output":[{"type":"message","status":"completed","content":[{"type":"output_text","text":"Plain answer"}]}]}`), nil
					case strings.HasSuffix(body.Input, "\n\nsecond query"):
						secondRequests.Add(1)
						return webResponse(http.StatusOK, headers, successfulResponsesSearchBody()), nil
					default:
						return nil, fmt.Errorf("unexpected query")
					}
				})
				runtime := newResponsesSearchRuntimeStub("offline-fixture")
				runtime.mapped = "deepseek-v4-pro"
				provider, err := NewOpenAIResponsesSearchProvider(client, "https://api.deepseek.com/v1/responses", "test-provider", "alias", runtime)
				if err != nil {
					t.Fatal(err)
				}
				authority := NetworkAuthority{Mode: "allowlist", AllowedTargets: []string{"api.deepseek.com"}}
				type result struct {
					rows []ProviderResult
					err  error
				}
				send := func(ctx context.Context, q string, reply chan<- result) {
					rows, err := provider.Search(ctx, q, 1, authority)
					reply <- result{rows: rows, err: err}
				}
				leader, stopLeader := context.WithCancel(t.Context())
				defer stopLeader()
				waiter, stopWaiter := context.WithCancel(t.Context())
				defer stopWaiter()
				first, second := make(chan result, 1), make(chan result, 1)
				go send(leader, "first query", first)
				<-firstStarted
				go send(waiter, "second query", second)
				synctest.Wait()
				if secondRequests.Load() != 0 {
					t.Fatal("cold probes were not serialized")
				}
				if tt.cancelWaiter {
					stopWaiter()
					synctest.Wait()
				}
				if tt.rotateSecret {
					runtime.rotate("rotated-offline-fixture")
				}
				if tt.remapModel {
					runtime.mu.Lock()
					runtime.mapped = "deepseek-v4-flash"
					runtime.mu.Unlock()
				}
				if tt.cancelLeader {
					stopLeader()
				} else {
					close(release)
				}
				a, b := <-first, <-second
				reason := func(r result) string {
					if r.err == nil {
						return ""
					}
					return nativeSearchQualificationReason(r.err)
				}
				wantA, wantB, wantRequests := NativeSearchReasonSearchNotPerformed, "", int32(1)
				switch {
				case tt.cancelLeader:
					wantA = NativeSearchReasonTransportUnavailable
				case tt.cancelWaiter:
					wantA, wantB, wantRequests = "", NativeSearchReasonTransportUnavailable, 0
				case tt.rejectRoute:
					wantA, wantB, wantRequests = NativeSearchReasonProviderRejected, NativeSearchReasonProviderRejected, 0
				}
				if tt.rotateSecret || tt.remapModel {
					wantB, wantRequests = NativeSearchReasonConfigurationChanged, 0
				}
				if reason(a) != wantA || reason(b) != wantB || firstRequests.Load() != 1 || secondRequests.Load() != wantRequests {
					t.Fatalf("first=%q (requests=%d), second=%q (requests=%d); want %q/1 and %q/%d", reason(a), firstRequests.Load(), reason(b), secondRequests.Load(), wantA, wantB, wantRequests)
				}
				if wantRequests == 1 && (len(b.rows) != 1 || b.rows[0].URL != "https://docs.example.com/report") {
					t.Fatalf("second query lost its own result: %#v", b.rows)
				}
			})
		})
	}
}
