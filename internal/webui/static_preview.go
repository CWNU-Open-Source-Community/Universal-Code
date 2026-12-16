package webui

import (
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

const StaticPreviewPath = "/static-preview.html"

//go:embed static-preview.html
var staticPreviewHTML string

// ServeStaticPreview isolates user code from both the authenticated workbench
// and the native browser. An empty format serves only the workbench receiver.
// A browser snapshot is self contained and cannot be embedded by another page.
func ServeStaticPreview(w http.ResponseWriter, r *http.Request, format string, content []byte) {
	ServeStaticPreviewAtSize(w, r, format, content, 0, 0)
}

// ServeStaticPreviewAtSize fixes only the inner document's CSS viewport. The
// host has validated the dimensions as part of the navigation payload.
// The workbench receiver always follows its visible pane.
func ServeStaticPreviewAtSize(w http.ResponseWriter, r *http.Request, format string, content []byte, width, height int) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=(), payment=(), usb=()")
	ancestor, frame := "'self'", "SAMEORIGIN"
	if format != "" {
		ancestor, frame = "'none'", "DENY"
	}
	h.Set("X-Frame-Options", frame)
	h.Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; form-action 'none'; "+
		"connect-src 'none'; frame-src 'none'; object-src 'none'; worker-src 'none'; "+
		"img-src data: blob:; font-src data:; media-src data: blob:; "+
		"script-src 'unsafe-inline'; style-src 'unsafe-inline'; sandbox allow-scripts; frame-ancestors "+ancestor)
	if r.Method == http.MethodHead {
		return
	}
	page := staticPreviewHTML
	if format != "" {
		// Marshal HTML-escapes <, > and &, so file bytes cannot terminate the
		// JSON script element and become markup in the outer document.
		data := map[string]any{"format": format, "content": string(content)}
		if width > 0 && height > 0 {
			data["viewport"] = map[string]int{"width": width, "height": height}
		}
		snapshot, _ := json.Marshal(data)
		page = strings.Replace(page, ">null</script>", ">"+string(snapshot)+"</script>", 1)
	}
	_, _ = io.WriteString(w, page)
}
