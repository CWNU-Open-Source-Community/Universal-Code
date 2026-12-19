package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/repository"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

func TestExecutableGitFilesInRepositoryPreviewAndDiff(t *testing.T) {
	root := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", root}, args...)...)
		hideSubprocessWindow(cmd)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s %v", args, out, err)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	git("config", "core.autocrlf", "false")
	write("build.sh", "#!/bin/sh\necho before\n")
	write("binary.dat", "before\x00")
	// Pin the Git mode independently of the host filesystem's executable bit.
	git("add", "--chmod=+x", "--", "build.sh", "binary.dat")
	git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "executable files")
	head := git("rev-parse", "HEAD")
	for _, name := range []string{"build.sh", "binary.dat"} {
		if entry := git("ls-tree", head, "--", name); !strings.HasPrefix(entry, "100755 blob ") {
			t.Fatalf("%s: %s", name, entry)
		}
	}
	write("build.sh", "#!/bin/sh\necho after\n")
	write("binary.dat", "after\x00")

	state, err := store.Open(filepath.Join(t.TempDir(), "repository.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = state.Close() })
	ws := store.WorkspaceRecord{ID: "workspace-executable-files", Name: "files", RootPath: root, CreatedAt: time.Now().UTC()}
	if err := state.SaveWorkspace(t.Context(), ws); err != nil {
		t.Fatal(err)
	}
	api, err := New(state, Config{AccessToken: testAccessToken, AppVersion: "test"})
	if err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/workspaces/" + ws.ID
	previewPath := base + "/repository-commits/" + head + "/file-preview?path="

	t.Run("commit preview reads historical text without running it", func(t *testing.T) {
		r := performSessionMessageRequest(t, api, http.MethodGet, previewPath+"build.sh", testAccessToken, "", "", nil)
		var got struct{ Data repository.CommitFilePreview }
		if r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &got) != nil {
			t.Fatalf("HTTP %d: %s", r.Code, r.Body)
		}
		p := got.Data
		if p.Path != "build.sh" || p.ObjectID != head || p.Kind != "executable" ||
			p.Content != "#!/bin/sh\necho before\n" || !p.ReadOnly || p.ProcessStarted || p.AuthorityGranted {
			t.Fatalf("unexpected preview: %+v", p)
		}
	})
	t.Run("commit preview still rejects binary content", func(t *testing.T) {
		r := performSessionMessageRequest(t, api, http.MethodGet, previewPath+"binary.dat", testAccessToken, "", "", nil)
		assertAPIError(t, r, http.StatusPreconditionFailed, "FAILED_PRECONDITION")
	})
	t.Run("workspace diff distinguishes text and binary from links", func(t *testing.T) {
		r := performSessionMessageRequest(t, api, http.MethodGet, base+"/repository-diff", testAccessToken, "", "", nil)
		var got struct{ Data repository.Diff }
		if r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &got) != nil {
			t.Fatalf("HTTP %d: %s", r.Code, r.Body)
		}
		d := got.Data
		if len(d.Items) != 2 || !d.ReadOnly || d.ProcessStarted || d.AuthorityGranted {
			t.Fatalf("unexpected diff: %+v", d)
		}
		items := map[string]repository.DiffItem{}
		for _, item := range d.Items {
			items[item.Path] = item
		}
		script, binary := items["build.sh"], items["binary.dat"]
		if script.ContentState != repository.DiffContentText || !script.StatisticsComplete ||
			script.AddedLines != 1 || script.DeletedLines != 1 ||
			!strings.Contains(script.Patch, "-echo before") || !strings.Contains(script.Patch, "+echo after") {
			t.Errorf("unexpected text diff: %+v", script)
		}
		if binary.ContentState != repository.DiffContentBinary || binary.Patch != "" || binary.StatisticsComplete {
			t.Errorf("unexpected binary diff: %+v", binary)
		}
	})
}
