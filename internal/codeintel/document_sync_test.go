package codeintel

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
)

// Explicit coordinates on the wire, independent of the client under test.
var syncRevisions = []struct {
	text string
	end  Position
}{
	{"package before", Position{0, 14}},
	{"header\r\n文🐉", Position{1, 3}},
	{"a\rb\n", Position{2, 0}},
	{"", Position{}},
	{"package after", Position{0, 13}},
}

func TestDocumentSyncAcrossEdits(t *testing.T) {
	for _, mode := range []string{"sync-incremental", "sync-incremental-options", "sync-full", "sync-full-options", "sync-disk", "sync-disk-options", "sync-open-only"} {
		t.Run(mode, func(t *testing.T) {
			root := testWorkspace(t)
			manager := testManager(t, root, mode, DefaultRequestTimeout)
			server := manager.Capabilities(t.Context(), helperWorkspaceID, root)[0]
			request := semanticRequest(root, server, ToolHover, "main.go", "", "")
			request.Position = Position{}
			for i, revision := range syncRevisions {
				if err := os.WriteFile(filepath.Join(root, "main.go"), []byte(revision.text), 0o600); err != nil {
					t.Fatal(err)
				}
				for range 2 { // Re-reading without an edit must not emit a new version.
					got, err := manager.Execute(t.Context(), request)
					if mode == "sync-open-only" && i != 0 {
						if apperror.CodeOf(err) != apperror.CodeFailedPrecondition {
							t.Fatalf("unsupported change returned state %q, err %v", got.State, err)
						}
						break
					}
					version := i + 1
					if strings.HasPrefix(mode, "sync-disk") {
						version = 0 // No open/change was sent to the disk-backed service.
					}
					want := fmt.Sprintf("v%d: %q", version, revision.text)
					if err != nil || got.State != EvidenceCurrent || got.Content != want {
						t.Fatalf("want %s; got %s (state %s), err %v", want, got.Content, got.State, err)
					}
				}
			}
		})
	}
}

func TestDocumentSyncRejectsUnadvertisedPositionEncoding(t *testing.T) {
	root := testWorkspace(t)
	manager := testManager(t, root, "sync-utf8", DefaultRequestTimeout)
	_, err := manager.InitializeServer(t.Context(), helperWorkspaceID, root, "test-lsp")
	if cause := errors.Unwrap(err); cause == nil || !strings.Contains(cause.Error(), "unsupported position encoding") {
		t.Fatalf("unsupported server position encoding: %v", err)
	}
}

func helperSyncCapability(mode string) any {
	switch mode {
	case "sync-incremental":
		return 2
	case "sync-incremental-options":
		return map[string]any{"openClose": true, "change": 2}
	case "sync-full-options":
		return map[string]any{"openClose": true, "change": 1}
	case "sync-open-only":
		return map[string]any{"openClose": true}
	case "sync-disk-options":
		return map[string]any{"openClose": false, "change": 2}
	case "sync-disk":
		return 0
	default:
		return 1
	}
}

// A subprocess with its own server-side buffer. Invalid notifications cannot
// advance its version; the next hover exposes the actual stored contents.
type syncFixtureDocument struct {
	text    string
	version int
}

func (d *syncFixtureDocument) notify(mode string, request rpcEnvelope) {
	var p struct {
		TextDocument struct {
			Text    string
			Version int
		}
		ContentChanges []struct {
			Range *Range
			Text  string
		}
	}
	if json.Unmarshal(request.Params, &p) != nil || p.TextDocument.Version != d.version+1 {
		return
	}
	switch request.Method {
	case "textDocument/didOpen":
		if d.version == 0 {
			d.version, d.text = p.TextDocument.Version, p.TextDocument.Text
		}
	case "textDocument/didChange":
		if d.version == 0 || len(p.ContentChanges) != 1 || mode == "sync-open-only" {
			return
		}
		change := p.ContentChanges[0]
		if strings.HasPrefix(mode, "sync-incremental") {
			if d.version > len(syncRevisions) || change.Range == nil || *change.Range != (Range{End: syncRevisions[d.version-1].end}) {
				return
			}
		} else if change.Range != nil { // Full services require text-only changes.
			return
		}
		d.version, d.text = p.TextDocument.Version, change.Text
	}
}

func (d syncFixtureDocument) hover(mode string) string {
	if strings.HasPrefix(mode, "sync-disk") && d.version == 0 {
		b, err := os.ReadFile("main.go")
		if err != nil {
			return err.Error()
		}
		d.text = string(b)
	}
	return fmt.Sprintf("v%d: %q", d.version, d.text)
}
