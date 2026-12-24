package httpapi

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/workspace"
)

func TestWorkspaceExplorerExactMentionWithinScanBudget(t *testing.T) {
	f := newAPIFixture(t)
	root := f.workspace.RootPath
	const wanted = "zzz-final.ts"
	for i := range workspace.MaxExplorerEntries {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("f%04d.ts", i)), []byte("ordinary"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, wanted), []byte("only after selection"), 0o600); err != nil {
		t.Fatal(err)
	}
	endpoint := "/api/v1/workspaces/" + f.workspace.ID + "/explore"
	read := func(query string) WorkspaceExplorerView {
		t.Helper()
		reply := f.get(t, endpoint+query)
		if reply.Code != http.StatusOK {
			t.Fatalf("%s = %d: %s", query, reply.Code, reply.Body.String())
		}
		var result WorkspaceExplorerView
		decodeData(t, reply, &result)
		return result
	}
	unauthorized := f.request(t, http.MethodGet, endpoint+"?preview=directory&entry="+wanted, "", "127.0.0.1:8765", "127.0.0.1:45000", nil)
	assertAPIError(t, unauthorized, http.StatusUnauthorized, "POLICY_DENIED")
	stage := ".universal-code-edit-in-progress"
	if err := os.WriteFile(filepath.Join(root, stage), []byte("staging"), 0o600); err != nil {
		t.Fatal(err)
	}
	if hidden := read("?preview=directory&entry=" + stage); len(hidden.Entries) != 0 || hidden.Content != "" {
		t.Fatal("staging metadata must not be suggested")
	}
	list := read("?preview=directory")
	if len(list.Entries) != workspace.MaxExplorerEntries || !list.Truncated {
		t.Fatalf("list entries=%d truncated=%t", len(list.Entries), list.Truncated)
	}
	for _, e := range list.Entries {
		if e.Name == wanted {
			t.Fatal("fixture did not cross display cap")
		}
	}
	probe := read("?preview=directory&entry=" + wanted)
	if probe.Kind != "directory" || len(probe.Entries) != 1 || probe.Entries[0].Name != wanted || !probe.Entries[0].Readable || probe.Content != "" || probe.ReturnedBytes != 0 || probe.Provenance.InstructionAuthorized {
		t.Fatalf("exact metadata: %+v", probe)
	}
	for _, name := range []string{"zzz-final", "missing.ts", "*.ts"} {
		got := read("?preview=directory&entry=" + url.QueryEscape(name))
		if len(got.Entries) != 0 || got.Truncated {
			t.Fatalf("%q should not match: %+v", name, got)
		}
	}
	denied := f.get(t, endpoint+"?path="+wanted+"&preview=directory")
	if denied.Code != http.StatusPreconditionFailed {
		t.Fatalf("file as directory: %d", denied.Code)
	}
	if selected := read("?path=" + wanted); selected.Content != "only after selection" {
		t.Fatalf("selected %v", selected)
	}
	for _, query := range []string{"?entry=x", "?preview=static&entry=x", "?preview=directory&entry=", "?preview=directory&entry=a%2Fb", "?preview=directory&entry=x&entry=y", "?preview=directory&preview=static"} {
		got := f.get(t, endpoint+query)
		if got.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", query, got.Code)
		}
	}
	for i := workspace.MaxExplorerEntries; i < workspace.MaxExplorerScanEntries+1; i++ {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("f%04d.ts", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	miss := read("?preview=directory&entry=not-listed.ts")
	if len(miss.Entries) != 0 || !miss.Truncated {
		t.Fatalf("scan limit must remain visible: %+v", miss)
	}
}
