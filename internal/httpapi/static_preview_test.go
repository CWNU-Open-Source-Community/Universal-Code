package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/webui"
)

func TestStaticPreviewUsesIsolatedPolicyAndLoopbackBoundary(t *testing.T) {
	fixture := newAPIFixture(t)
	api, err := New(fixture.store, Config{AccessToken: testAccessToken, UIHandler: http.NotFoundHandler()})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		method, path, token, host string
		status                    int
	}{
		{"GET", webui.StaticPreviewPath, "", "127.0.0.1", 200},
		{"HEAD", webui.StaticPreviewPath, "", "localhost", 200},
		{"POST", webui.StaticPreviewPath, "", "localhost", 405},
		{"GET", webui.StaticPreviewPath + "?path=a", "", "localhost", 400},
		{"GET", webui.StaticPreviewPath, testAccessToken, "localhost", 400},
		{"GET", webui.StaticPreviewPath, "", "external.example", 403},
	} {
		res := performRequest(t, api, test.method, test.path, test.token, test.host, "127.0.0.1:50123", nil)
		if res.Code != test.status {
			t.Fatalf("%s %s got %d, want %d", test.method, test.path, res.Code, test.status)
		}
		if res.Code != 200 {
			assertUISecurityHeaders(t, res, "")
			continue
		}
		csp := res.Header().Get("Content-Security-Policy")
		if !strings.Contains(csp, "frame-ancestors 'self'") || res.Header().Get("X-Frame-Options") != "SAMEORIGIN" ||
			strings.Contains(csp, "allow-same-origin") || !strings.Contains(csp, "sandbox allow-scripts;") ||
			(test.method == "GET") != strings.Contains(res.Body.String(), "uc-static-preview-ready") {
			t.Fatalf("unexpected preview response: %v", res.Header())
		}
	}
}
