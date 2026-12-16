//go:build workbenchjourney

package httpapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/webui"
)

// Run with go test -tags workbenchjourney ./internal/httpapi -run StaticPreviewBrowser.
// Use the real response policy: jsdom does not implement nested sandboxing or CSP.
func TestStaticPreviewBrowser(t *testing.T) {
	ui := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<!doctype html><title>Workbench</title><input id=private value=private>")
	})
	api, err := New(newAPIFixture(t).store, Config{AccessToken: testAccessToken, UIHandler: ui})
	if err != nil {
		t.Fatal(err)
	}
	var reached atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/escape" {
			reached.Add(1)
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/phone" {
			webui.ServeStaticPreviewAtSize(w, r, "html", []byte(`<style>@media (max-width:400px){button{width:100px}}</style><button onclick="this.id='clicked'">OK</button>`), 390, 844)
			return
		}
		if r.URL.Path == "/snapshot" {
			webui.ServeStaticPreview(w, r, "html", []byte("<svg id='snapshot-test'></svg>"))
			return
		}
		api.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "scripts/static-preview-smoke.mjs", server.URL)
	cmd.Dir = "../../web"
	t.Cleanup(func() {
		if n := reached.Load(); n != 0 {
			t.Errorf("%d requests escaped the isolated frame", n)
		}
	})
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("browser isolation failed: %v\n%s", err, output)
	}
}
