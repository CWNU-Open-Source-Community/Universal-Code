package llm

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type catalogDeadlineRuntime struct{ stall bool }

func (r catalogDeadlineRuntime) ResolveCredential(ctx context.Context) (string, error) {
	if r.stall {
		<-ctx.Done()
		return "", errors.New("private-fixture-resolver-error")
	}
	return "fixture", nil
}
func (catalogDeadlineRuntime) MapModel(model string) (string, error)           { return model, nil }
func (catalogDeadlineRuntime) Apply(string, http.Header, map[string]any) error { return nil }
func (catalogDeadlineRuntime) BindingDigest() string                           { return strings.Repeat("a", 64) }

type catalogBlockingBody struct {
	ctx    context.Context
	closed bool
}

func (b *catalogBlockingBody) Read([]byte) (int, error) { <-b.ctx.Done(); return 0, b.ctx.Err() }
func (b *catalogBlockingBody) Close() error             { b.closed = true; return nil }

func TestCatalogDistinguishesOwnerDeadlineFromDiscoveryBudget(t *testing.T) {
	for _, stage := range []string{"credential", "headers", "body"} {
		for _, stop := range []string{"discovery budget", "caller deadline", "caller cancel"} {
			t.Run(stage+"/"+stop, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					start := time.Now()
					ctx := t.Context()
					var wantCause error
					wantKind := OutcomeRetryable
					wantDelay := 20 * time.Second
					switch stop {
					case "caller deadline":
						var cancel context.CancelFunc
						ctx, cancel = context.WithTimeout(ctx, 3*time.Second)
						defer cancel()
						wantKind, wantCause, wantDelay = OutcomeCancelled, context.DeadlineExceeded, 3*time.Second
					case "caller cancel":
						var cancel context.CancelCauseFunc
						ctx, cancel = context.WithCancelCause(ctx)
						defer cancel(nil)
						time.AfterFunc(3*time.Second, func() { cancel(errors.New("private-fixture-operator-cause")) })
						wantKind, wantCause, wantDelay = OutcomeCancelled, context.Canceled, 3*time.Second
					}
					var body *catalogBlockingBody
					calls := 0
					client := &http.Client{Transport: metadataTestTransport(func(r *http.Request) (*http.Response, error) {
						calls++
						if stage == "headers" {
							<-r.Context().Done()
							return nil, r.Context().Err()
						}
						body = &catalogBlockingBody{ctx: r.Context()}
						return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
					})}
					_, err := FetchModelCatalog(ctx, ModelCatalogRequest{Provider: "catalog-test", EndpointURL: "https://fixture.invalid/v1",
						Transport: HarnessTransportOpenAIResponses, Runtime: catalogDeadlineRuntime{stall: stage == "credential"}, HTTPClient: client})
					var got *ProviderError
					if !errors.As(err, &got) || got.Kind != wantKind {
						t.Fatalf("at %s: got %v, want %s", time.Since(start), err, wantKind)
					}
					if time.Since(start) != wantDelay || (stage == "credential" && calls != 0) || (stage != "credential" && calls != 1) || (body != nil && !body.closed) {
						t.Fatalf("unexpected duration %s, requests %d, body %#v", time.Since(start), calls, body)
					}
					if wantCause == nil {
						if got.Reason != ProviderFailureNetwork || got.Cause != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
							t.Fatalf("internal timeout leaked as caller stop: %+v", got)
						}
					} else if !errors.Is(err, wantCause) {
						t.Fatalf("lost standard caller cause: %v", got)
					}
					if strings.Contains(err.Error(), "private-fixture") {
						t.Fatal("untrusted detail escaped")
					}
				})
			})
		}
	}
}

var _ io.ReadCloser = (*catalogBlockingBody)(nil)
