package desktop

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/browserruntime"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runner"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/workspace"
)

func TestWorkspacePreviewBoundToNavigation(t *testing.T) {
	// The resolver returns a registered, canonical root. A Windows runner
	// may expose its temporary directory through an 8.3 alias.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := toolgateway.AgentBrowserCallAuthority{RunID: "run", WorkspaceID: "ws", Role: domain.AgentRoleRoot}
	var revoked atomic.Bool
	host := workspacePreviewHost{
		run: func(context.Context, string) (domain.Run, error) { return domain.Run{}, nil },
		resolve: func(_ context.Context, run, ws string) (string, string, error) {
			if run != a.RunID || ws != a.WorkspaceID {
				return "", "", errors.New("unexpected workspace")
			}
			return "file-ws", root, nil
		},
		check: func(_ context.Context, checked toolgateway.AgentBrowserCallAuthority) error {
			if revoked.Load() || !checked.Equal(a) {
				return errors.New("expired")
			}
			return nil
		},
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("index.HTML", "<title>delivered</title>")
	write(".gitignore", "ignore.svg\n")
	write("ignore.svg", "<svg/>")
	write("huge.htm", strings.Repeat("x", workspace.MaxAgentCodeReadBytes+1))
	write("long.htm", strings.Repeat("x\n", workspace.MaxAgentCodeReadLines+1))
	write(".hidden.html", "<title>hidden</title>")
	write("empty.svg", "  ")
	write("unsafe.htm", "<div>-----BEGIN OPENSSH PRIVATE KEY-----\nsecret\n-----END OPENSSH PRIVATE KEY-----</div>")
	for _, name := range []string{"../index.HTML", filepath.Join(root, "index.HTML"), "notes.txt", "ignore.svg", "huge.htm", "long.htm", ".hidden.html", "empty.svg", "unsafe.htm"} {
		if _, err := host.open(t.Context(), a, name, nil); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
	worker := a
	worker.Role = domain.AgentRoleSpecialist
	if _, err := host.open(t.Context(), worker, "index.HTML", nil); err == nil {
		t.Fatal("accepted worker")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	size := toolgateway.AgentBrowserViewport{Width: 390, Height: 844}
	target, err := host.open(ctx, a, "index.HTML", &size)
	if err != nil {
		t.Fatal(err)
	}
	if actual, ok := runner.CanonicalCommandServiceURL(target); !ok || actual != target || !browserruntime.IsWorkspacePreviewURL(target) || strings.Contains(target, "index.HTML") {
		t.Fatal("not an opaque local URL")
	}
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}
	request := func(method, url, hostname, site string, want int) string {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		if hostname != "" {
			req.Host = hostname
		}
		req.Header.Set("Sec-Fetch-Site", site)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil || want != res.StatusCode {
			t.Fatalf("want %d, got %d %v", want, res.StatusCode, err)
		}
		return string(b)
	}
	request("POST", target, "", "", 404)
	request("GET", target+"?file=other", "", "", 404)
	request("GET", target, "attacker.invalid", "", 404)
	request("GET", target, "", "cross-site", 404)
	write("index.HTML", "<title>changed</title>")
	size.Width = 800
	page := request("GET", target, "", "none", 200)
	if !strings.Contains(page, `"viewport":{"height":844,"width":390}`) {
		t.Fatal("issued viewport was not pinned")
	}
	if !strings.Contains(page, "delivered") || strings.Contains(page, "changed") {
		t.Fatal("served a different snapshot")
	}
	if res, err := client.Get(target); err == nil {
		res.Body.Close()
		if res.StatusCode == 200 {
			t.Fatal("navigation replayed")
		}
	}
	second, err := host.open(ctx, a, "index.HTML", nil)
	if err != nil {
		t.Fatal(err)
	}
	revoked.Store(true)
	request("GET", second, "", "none", 404)
	cancel()
	deadline := time.Now().Add(2 * time.Second)
	for {
		res, err := client.Get(second)
		if err != nil {
			break
		}
		res.Body.Close()
		if time.Now().After(deadline) {
			t.Fatal("preview listener survived navigation")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
