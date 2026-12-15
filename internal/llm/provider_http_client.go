package llm

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"
)

const (
	// DefaultProviderRequestTimeout bounds non-streaming requests and
	// inactivity on a stream with no explicit operator deadline.
	DefaultProviderRequestTimeout = 60 * time.Second
	// MaxProviderRequestTimeout limits the resources one explicitly configured
	// long request can retain. Earlier caller and Run deadlines still apply.
	MaxProviderRequestTimeout = 30 * time.Minute
	defaultProviderTimeout    = DefaultProviderRequestTimeout
)

func providerHTTPClient(source *http.Client) (*http.Client, error) {
	client := &http.Client{}
	if source != nil {
		copy := *source
		client = &copy
	}
	if client.Timeout < 0 || client.Timeout > MaxProviderRequestTimeout {
		return nil, errors.New("provider request timeout must be positive and at most 30 minutes")
	}
	if client.Timeout == 0 {
		client.Timeout = defaultProviderTimeout
	}
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return client, nil
}

func applyOpenAIRequestHeaders(request *http.Request, stream bool, secret string,
	runtime HTTPProviderRuntime,
) error {
	request.Header.Set("Content-Type", "application/json")
	if stream {
		request.Header.Set("Accept", "text/event-stream")
	} else {
		request.Header.Set("Accept", "application/json")
	}
	if secret != "" {
		request.Header.Set("Authorization", "Bearer "+secret)
	}
	return applyProviderRequestHeaders(runtime, secret, request.Header)
}

// doProviderStream preserves explicit total deadlines, including a deliberate
// 60-second setting. Only default streams get a renewable inactivity timer.
// The earlier caller or Run deadline and a hard per-request bound still apply.
func doProviderStream(client *http.Client, req *http.Request, useDefault bool) (*http.Response, error) {
	if !useDefault {
		return client.Do(req)
	}
	stream := *client
	stream.Timeout = MaxProviderRequestTimeout
	ctx, cancel := context.WithCancelCause(req.Context())
	idle := time.AfterFunc(DefaultProviderRequestTimeout, func() { cancel(context.DeadlineExceeded) })
	resp, err := stream.Do(req.WithContext(ctx))
	if err != nil {
		idle.Stop()
		cancel(nil)
		return resp, err
	}
	idle.Reset(DefaultProviderRequestTimeout)
	resp.Body = &providerStreamBody{ReadCloser: resp.Body, idle: idle, cancel: cancel}
	return resp, nil
}

type providerStreamBody struct {
	io.ReadCloser
	idle   *time.Timer
	cancel context.CancelCauseFunc
}

func (b *providerStreamBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 && err == nil {
		b.idle.Reset(DefaultProviderRequestTimeout)
	}
	return n, err
}

func (b *providerStreamBody) Close() error {
	b.idle.Stop()
	b.cancel(nil)
	return b.ReadCloser.Close()
}
