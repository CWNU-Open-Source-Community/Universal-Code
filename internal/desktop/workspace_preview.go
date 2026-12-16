package desktop

import (
	"context"
	"crypto/rand"
	"errors"
	"net"
	"net/http"
	"path"
	"strings"
	"sync/atomic"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/browserruntime"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/projectconfig"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/webui"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/workspace"
)

// The host never publishes a directory. The gateway has bound the request to
// the browser session and the model's literal workspace path, not a URL.
type workspacePreviewHost struct {
	run     func(context.Context, string) (domain.Run, error)
	resolve toolgateway.AgentCodeWorkspaceResolver
	check   func(context.Context, toolgateway.AgentBrowserCallAuthority) error
}

func (h workspacePreviewHost) open(ctx context.Context, a toolgateway.AgentBrowserCallAuthority, name string, viewport *toolgateway.AgentBrowserViewport) (string, error) {
	format := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	if format == "htm" {
		format = "html"
	}
	if (format != "html" && format != "svg") || a.Role != domain.AgentRoleRoot {
		return "", errors.New("preview requires a root-owned HTML or SVG document")
	}
	if err := h.check(ctx, a); err != nil {
		return "", err
	}
	run, err := h.run(ctx, a.RunID)
	if err != nil {
		return "", err
	}
	policy, err := projectconfig.PathPolicy(run.Config)
	if err != nil {
		return "", err
	}
	id, root, err := h.resolve(ctx, a.RunID, a.WorkspaceID)
	if err != nil {
		return "", err
	}
	// Use the same workspace, exclusions, link checks and secret filtering
	// as workspace_read. Never execute a partially delivered document.
	file, err := workspace.AgentCodeReadFile(root, id, name, 1, workspace.MaxAgentCodeReadLines, false, policy)
	if err != nil {
		return "", err
	}
	if file.Truncated || file.RedactionCount != 0 || strings.TrimSpace(file.Content) == "" {
		return "", errors.New("preview requires complete, non-redacted text")
	}
	var size toolgateway.AgentBrowserViewport
	if viewport != nil {
		size = *viewport
	}
	return servePreviewOnce(ctx, format, []byte(file.Content), size, func(ctx context.Context) bool {
		return h.check(ctx, a) == nil
	})
}

// A separate loopback origin prevents the page inheriting application cookies,
// bindings or API credentials. Only the active navigation can claim this URL.
// Unused listeners expire on cancellation even if navigation was rejected.
func servePreviewOnce(ctx context.Context, format string, body []byte, size toolgateway.AgentBrowserViewport, active func(context.Context) bool) (string, error) {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	lifetime, stop := context.WithTimeout(ctx, 30*time.Second)
	host, target := listener.Addr().String(), browserruntime.WorkspacePreviewPathPrefix+rand.Text()
	var claimed atomic.Bool
	server := &http.Server{
		ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 10 * time.Second, MaxHeaderBytes: 16 << 10,
		BaseContext: func(net.Listener) context.Context { return lifetime },
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			site := r.Header.Get("Sec-Fetch-Site")
			if r.Method != http.MethodGet || r.RequestURI != target || r.Host != host ||
				r.ContentLength != 0 || r.Header.Get("Origin") != "" ||
				(site != "" && site != "none") || r.Context().Err() != nil || !active(r.Context()) ||
				!claimed.CompareAndSwap(false, true) {
				http.NotFound(w, r)
				return
			}
			// Stop accepting connections but let this response flush before the
			// caller cancels its per-navigation context.
			defer listener.Close()
			w.Header().Set("Connection", "close")
			webui.ServeStaticPreviewAtSize(w, r, format, body, size.Width, size.Height)
		}),
	}
	server.SetKeepAlivesEnabled(false)
	context.AfterFunc(lifetime, func() { _ = server.Close() })
	go func() {
		if err := server.Serve(listener); !errors.Is(err, net.ErrClosed) {
			stop()
		}
	}()
	return "http://" + host + target, nil
}
