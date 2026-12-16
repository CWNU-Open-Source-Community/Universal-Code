package httpapi

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/workspace"
)

func TestWorkspaceExplorerHTTPStaticPreviewBounds(t *testing.T) {
	f := newAPIFixture(t)
	base := "/api/v1/workspaces/" + f.workspace.ID + "/explore?path="
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(f.workspace.RootPath, path), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path, query string) WorkspaceExplorerView {
		t.Helper()
		var file WorkspaceExplorerView
		decodeData(t, f.get(t, base+path+query), &file)
		if file.WorkspaceID != f.workspace.ID || file.Kind != "file" || file.Path != path || file.RootPathExposed ||
			file.Provenance.SourceKind != session.SourceWorkspaceFile || file.Provenance.SourceRef != path ||
			file.Provenance.InstructionAuthorized || file.Provenance.ContentSHA256 != session.ContentSHA256(file.Content) ||
			file.ReturnedBytes != len(file.Content) {
			t.Fatalf("invalid explorer evidence for %s%s", path, query)
		}
		return file
	}
	const preview = "&preview=static"
	const name = "page.HTML"
	const tail = "<p>文件末尾</p>"
	body := strings.Repeat("a", workspace.MaxExplorerPreviewBytes-len(tail)) + tail
	write(name, body)
	unauthorized := f.request(t, http.MethodGet, base+name+preview, "", "127.0.0.1:8765", "127.0.0.1:45000", nil)
	assertAPIError(t, unauthorized, http.StatusUnauthorized, "POLICY_DENIED")
	assertAPIError(t, f.get(t, base+"../outside.html"+preview), http.StatusForbidden, "POLICY_DENIED")
	for _, query := range []string{"&preview", "&preview=", "&preview=STATIC", "&preview=static%20",
		"&preview=other", preview + preview, preview + "&preview=%zz", preview + "&path=page.htm", preview + "&extra=1"} {
		assertAPIError(t, f.get(t, base+name+query), http.StatusBadRequest, "INVALID_ARGUMENT")
	}

	ordinary := read(name, "")
	if !ordinary.Truncated || ordinary.Content != body[:workspace.MaxExplorerReadBytes] || ordinary.TotalBytes != int64(len(body)) {
		t.Fatal("default explorer changed the evidence projection")
	}
	full := read(name, preview)
	if full.Truncated || full.Content != body || full.TotalBytes != int64(len(body)) ||
		full.Provenance.ContentSHA256 == ordinary.Provenance.ContentSHA256 {
		t.Fatal("static preview did not return the full file with its own digest")
	}
	if again := read(name, ""); !again.Truncated || again.Provenance.ContentSHA256 != ordinary.Provenance.ContentSHA256 {
		t.Fatal("preview changed subsequent evidence reads")
	}
	write("notes.txt", body)
	if text := read("notes.txt", preview); !text.Truncated || text.Content != ordinary.Content {
		t.Fatal("static preview expanded an ordinary text file")
	}
	write("large.svg", body+"x")
	if large := read("large.svg", preview); !large.Truncated || large.Content != body || large.TotalBytes != int64(len(body)+1) {
		t.Fatal("oversized SVG was not marked as truncated")
	}
	write("redacted.htm", ordinary.Content+"\nSESSION_SECRET=fixture-value\n")
	if redacted := read("redacted.htm", preview); redacted.RedactionCount != 1 ||
		strings.Contains(redacted.Content, "fixture-value") || !strings.Contains(redacted.Content, "[REDACTED:secret]") {
		t.Fatal("preview disclosed or missed a secret beyond the original read bound")
	}
}
