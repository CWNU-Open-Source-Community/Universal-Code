package webui

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStaticPreviewSnapshotEscapesSourceAndForbidsNetwork(t *testing.T) {
	const file = "</script><script>throw 'test'</script><svg/>"
	w := httptest.NewRecorder()
	ServeStaticPreview(w, httptest.NewRequest("GET", "/", nil), "html", []byte(file))
	body := w.Body.String()
	if strings.Contains(body, file) || strings.Count(body, "</script>") != 2 {
		t.Fatal("untrusted template reached outer markup")
	}
	_, rest, _ := strings.Cut(body, "type=\"application/json\">")
	raw, _, _ := strings.Cut(rest, "</script>")
	var data struct{ Format, Content string }
	if json.Unmarshal([]byte(raw), &data) != nil || data.Content != file || data.Format != "html" {
		t.Fatal("snapshot did not preserve document")
	}
	csp := w.Header().Get("Content-Security-Policy")
	for _, required := range []string{"frame-ancestors 'none'", "frame-src 'none'", "connect-src 'none'", "base-uri 'none'", "form-action 'none'", "default-src 'none'", "sandbox allow-scripts;"} {
		if !strings.Contains(csp, required) {
			t.Fatalf("missing %s", required)
		}
	}
}
