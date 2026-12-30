package webevidence

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAnthropicSearchRotatedBindingsHaveBoundedReadiness(t *testing.T) {
	runtime := newResponsesSearchRuntimeStub("rotation-0")
	var calls atomic.Int32
	client := responsesSearchTestClient(t, func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return webResponse(http.StatusOK, http.Header{"Content-Type": {"application/json"}},
			`{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"server_tool_use","id":"srvtoolu_1","name":"web_search","input":{"query":"release"}},{"type":"web_search_tool_result","tool_use_id":"srvtoolu_1","content":[{"type":"web_search_result","url":"https://docs.example.com/release","title":"Release"}]}]}`), nil
	})
	p, err := NewAnthropicSearchProvider(client, "https://api.vendor.com/v1", "binding-rotation", "model", runtime)
	if err != nil {
		t.Fatal(err)
	}
	const rotations = 64
	for i := range rotations {
		runtime.rotate(fmt.Sprintf("rotation-%d", i))
		if _, err := p.Qualify(t.Context(), responsesSearchAuthority()); err != nil {
			t.Fatal(err)
		}
	}
	if len(p.ready) > nativeSearchCacheLimit {
		t.Errorf("%d credential generations still marked ready (limit %d)", len(p.ready), nativeSearchCacheLimit)
	}
	runtime.rotate(fmt.Sprintf("rotation-%d", rotations-1))
	if _, err := p.Qualify(t.Context(), responsesSearchAuthority()); err != nil || calls.Load() != rotations {
		t.Fatalf("newest observation missed: calls=%d err=%v", calls.Load(), err)
	}
	runtime.rotate("rotation-0")
	if got := p.QualificationSnapshot(t.Context(), responsesSearchAuthority()); got.Status != SearchQualificationUnqualified {
		t.Errorf("old credential generation = %q, should require observation again", got.Status)
	}
	if _, err := p.Qualify(t.Context(), responsesSearchAuthority()); err != nil || calls.Load() != rotations+1 {
		t.Fatalf("old binding was not re-probed: calls=%d err=%v", calls.Load(), err)
	}
}

func TestAnthropicSearchRequestCacheBoundsWritesAndNeverEvictsOnRead(t *testing.T) {
	const limit = 16
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newCache := func() *AnthropicSearchProvider {
		return &AnthropicSearchProvider{negative: make(map[[sha256.Size]byte]anthropicSearchNegative), now: func() time.Time { return now }}
	}
	key := func(i int) [sha256.Size]byte { return sha256.Sum256([]byte(fmt.Sprint(i))) }
	write := func(p *AnthropicSearchProvider, i int) {
		p.storeNegative(key(i), nativeSearchError(NativeSearchReasonQueryTooLong), true)
	}
	t.Run("full reads leave live entries intact; expiry and refresh", func(t *testing.T) {
		p := newCache()
		for i := range limit {
			write(p, i)
		}
		if got := p.cachedNegative(key(-1)); got != "" || len(p.negative) != limit {
			t.Fatalf("miss evicted live records: reason=%q retained=%d", got, len(p.negative))
		}
		write(p, 0)
		write(p, limit)
		for _, i := range []int{0, 2, limit} {
			if got := p.cachedNegative(key(i)); got != NativeSearchReasonQueryTooLong {
				t.Errorf("new or refreshed key %d was evicted: %q", i, got)
			}
		}
		if got := p.cachedNegative(key(1)); got != "" {
			t.Errorf("oldest observation survived overflow: %s", got)
		}
		now = now.Add(15 * time.Second)
		if got := p.cachedNegative(key(0)); got != "" {
			t.Errorf("expired observation returned: %s", got)
		}
	})
	t.Run("simultaneous completions bounded before next read", func(t *testing.T) {
		p := newCache()
		var workers sync.WaitGroup
		start := make(chan struct{})
		for i := range 4 * limit {
			workers.Go(func() { <-start; write(p, i) })
		}
		close(start)
		workers.Wait()
		if got := len(p.negative); got != limit {
			t.Fatalf("writers retained %d observations, want %d", got, limit)
		}
	})
}

func TestResponsesSearchObservationOrderDoesNotRetainRemovedBindings(t *testing.T) {
	runtime := newResponsesSearchRuntimeStub("order")
	p, err := NewOpenAIResponsesSearchProvider(nil, "https://api.vendor.com/v1/responses", "order-fixture", "model", runtime)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p.now = func() time.Time { return now }
	for i := range 64 {
		runtime.rotate(fmt.Sprintf("order-%d", i))
		state, err := p.resolveState(context.Background(), responsesSearchAuthority())
		if err != nil {
			t.Fatal(err)
		}
		p.storeTool(state, nativeSearchTool)
		p.storeNegative(state, nativeSearchError(NativeSearchReasonProviderRejected), true)
		now = now.Add(nativeSearchRejectedNegativeTTL)
		if got := p.cachedNegative(state); got != nil {
			t.Fatalf("expired entry still present: %v", got)
		}
		p.storeTool(state, nativeSearchPreviewTool)
		p.invalidateTool(state, nativeSearchPreviewTool)
	}
	if a, b := len(p.cacheOrder), len(p.negativeOrder); a != 0 || b != 0 {
		t.Fatalf("empty lookup maps retain %d positive and %d negative ordering keys", a, b)
	}
}
