package llm

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type inferenceStopRuntime struct {
	resolve                     func(context.Context) (string, error)
	resolutions, customizations int
}

func (r *inferenceStopRuntime) ResolveCredential(ctx context.Context) (string, error) {
	r.resolutions++
	return r.resolve(ctx)
}
func (*inferenceStopRuntime) MapModel(m string) (string, error)    { return m, nil }
func (*inferenceStopRuntime) BindingDigest() string                { return strings.Repeat("b", 64) }
func (*inferenceStopRuntime) AllowsCredentialEndpoint(string) bool { return true }
func (r *inferenceStopRuntime) Apply(string, http.Header, map[string]any) error {
	r.customizations++
	return nil
}

func TestProviderDispatchCredentialCancellation(t *testing.T) {
	type mode struct{ name, entry string }
	entries := []mode{
		{"chat", "Chat"}, {"chat", "StreamChat"}, {"chat", "ListModels"},
		{"responses", "Chat"}, {"responses", "StreamChat"}, {"responses", "ListModels"},
		{"anthropic", "Chat"}, {"anthropic", "StreamChat"}, {"anthropic", "ListModels"},
		{"chatgpt", "Chat"}, {"chatgpt", "StreamChat"}, {"chatgpt", "ListModels"},
	}
	for _, entry := range entries {
		for _, phase := range []string{"already_canceled", "resolver_canceled", "resolver_deadline", "late_success", "unrelated_failure"} {
			t.Run(entry.name+"/"+entry.entry+"/"+phase, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					const private = "synthetic-private-cancellation-detail"
					ctx, stop := context.WithCancelCause(t.Context())
					defer stop(nil)
					var target error = context.Canceled
					if phase == "already_canceled" {
						stop(errors.New(private))
					}
					if phase == "resolver_deadline" {
						var cancel context.CancelFunc
						ctx, cancel = context.WithTimeoutCause(ctx, time.Second, errors.New(private))
						defer cancel()
						target = context.DeadlineExceeded
					}
					rt := &inferenceStopRuntime{resolve: func(c context.Context) (string, error) {
						switch phase {
						case "resolver_canceled":
							stop(errors.New(private))
						case "resolver_deadline":
							<-c.Done()
						case "late_success":
							stop(errors.New(private))
							return "fixture", nil
						case "unrelated_failure":
							return "", errors.Join(context.Canceled, errors.New(private))
						}
						return "", errors.New(private)
					}}
					tr := &countingKeylessTransport{}
					client := &http.Client{Transport: tr}
					var p Provider
					var err error
					switch entry.name {
					case "chat":
						p, err = NewOpenAICompatibleProvider(OpenAICompatibleConfig{Name: "fixture", DefaultModel: "model", BaseURL: "https://fixture.invalid", Runtime: rt, HTTPClient: client})
					case "responses":
						p, err = NewOpenAIResponsesProvider(OpenAIResponsesConfig{Name: "fixture", DefaultModel: "model", BaseURL: "https://fixture.invalid", Runtime: rt, HTTPClient: client})
					case "anthropic":
						p, err = NewAnthropicCompatibleProvider(AnthropicCompatibleConfig{Name: "fixture", DefaultModel: "model", BaseURL: "https://fixture.invalid", Runtime: rt, HTTPClient: client})
					case "chatgpt":
						p, err = NewChatGPTProvider(ChatGPTProviderConfig{Name: "fixture", DefaultModel: "model", Runtime: rt, HTTPClient: client})
					}
					if err != nil {
						t.Fatal(err)
					}
					req := ChatRequest{Messages: []Message{{Role: "user", Content: "hello"}}}
					switch entry.entry {
					case "Chat":
						_, err = p.Chat(ctx, req)
					case "StreamChat":
						_, err = p.StreamChat(ctx, req)
					case "ListModels":
						_, err = p.ListModels(ctx)
					}
					if err == nil || strings.Contains(err.Error(), private) {
						t.Fatalf("unsafe or missing error: %v", err)
					}
					if phase == "unrelated_failure" {
						if ctx.Err() != nil || ProviderErrorKind(err) != OutcomePermanent || errors.Is(err, context.Canceled) {
							t.Fatalf("resolver-only failure incorrectly reported: %v", err)
						}
					} else if ProviderErrorKind(err) != OutcomeCancelled || !errors.Is(err, target) || errors.Is(err, context.Cause(ctx)) && context.Cause(ctx) != target {
						t.Errorf("caller stop lost/exposed: kind=%s expected=%v got=%v", ProviderErrorKind(err), target, err)
					}
					want := 1
					if phase == "already_canceled" {
						want = 0
					}
					if rt.resolutions != want || rt.customizations != 0 || tr.calls.Load() != 0 {
						t.Errorf("unexpected work: resolve=%d want=%d customize=%d HTTP=%d", rt.resolutions, want, rt.customizations, tr.calls.Load())
					}
				})
			})
		}
	}
}

func TestFetchModelCatalogCredentialStop(t *testing.T) {
	fetch := func(t *testing.T, ctx context.Context, rt HTTPProviderRuntime) error {
		t.Helper()
		tr := &countingKeylessTransport{}
		_, err := FetchModelCatalog(ctx, ModelCatalogRequest{
			Provider: "fixture", EndpointURL: "https://fixture.invalid", Transport: HarnessTransportOpenAIChatCompletions,
			APIKey: "fixture", Runtime: rt, HTTPClient: &http.Client{Transport: tr},
		})
		if n := tr.calls.Load(); n != 0 {
			t.Fatalf("catalog started %d HTTP requests", n)
		}
		return err
	}
	t.Run("already_canceled_static_key", func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		stop()
		err := fetch(t, ctx, nil)
		if !errors.Is(err, context.Canceled) || ProviderErrorKind(err) != OutcomeCancelled {
			t.Fatalf("expected caller cancellation, got %v (kind %v)", err, ProviderErrorKind(err))
		}
	})
	t.Run("catalog_deadline_during_lookup", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			parent := t.Context()
			rt := &inferenceStopRuntime{resolve: func(lookup context.Context) (string, error) {
				// No caller timer: only the catalog's own deadline can end this lookup.
				<-lookup.Done()
				return "late-credential", nil
			}}
			err := fetch(t, parent, rt)
			var pe *ProviderError
			if !errors.As(err, &pe) || pe.Kind != OutcomeRetryable || pe.Reason != ProviderFailureNetwork {
				t.Fatalf("expected retryable network failure on catalog timeout, got kind=%s reason=%s: %v", ProviderErrorKind(err), ProviderErrorReason(err), err)
			}
			if parent.Err() != nil || pe.Cause != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("catalog budget expiry reported as a caller stop: parent=%v, cause=%v, err=%v", parent.Err(), pe.Cause, err)
			}
			if rt.resolutions != 1 || rt.customizations != 0 {
				t.Fatalf("resolve=%d customize=%d", rt.resolutions, rt.customizations)
			}
		})
	})
	t.Run("resolver_only_deadline", func(t *testing.T) {
		rt := &inferenceStopRuntime{resolve: func(context.Context) (string, error) {
			return "", context.DeadlineExceeded
		}}
		err := fetch(t, t.Context(), rt)
		var pe *ProviderError
		if !errors.As(err, &pe) || pe.Kind != OutcomePermanent || pe.Message != "model catalog credential is unavailable" || errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected catalog's permanent credential diagnostic, got %v", err)
		}
	})
}
