package httpapi

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

func TestRepositoryFileHistoryAcrossDirectoryInterval(t *testing.T) {
	root := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", root}, args...)...)
		hideSubprocessWindow(cmd)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, path), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(subject string) string {
		t.Helper()
		git("add", "-A")
		git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
			"-c", "commit.gpgsign=false", "commit", "-qm", subject)
		return git("rev-parse", "HEAD")
	}

	state, err := store.Open(filepath.Join(t.TempDir(), "repository.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = state.Close() })
	ws := store.WorkspaceRecord{ID: "workspace-history", Name: "test", RootPath: root, CreatedAt: time.Now().UTC()}
	if err := state.SaveWorkspace(t.Context(), ws); err != nil {
		t.Fatal(err)
	}
	api, err := New(state, Config{AccessToken: testAccessToken})
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/workspaces/" + ws.ID + "/repository-file-history?path=settings"

	git("init", "-q")
	git("config", "gc.auto", "0")
	write("settings", "original content\n")
	first := commit("create settings file")
	git("rm", "-q", "--", "settings")
	if err := os.Mkdir(filepath.Join(root, "settings"), 0o700); err != nil {
		t.Fatal(err)
	}
	write("settings/child.txt", "child content\n")
	directory := commit("replace file with a directory")
	write("settings/child.txt", "another child content\n")
	commit("edit child only")

	// A directory at HEAD is not a request for recursive directory history.
	dir := performSessionMessageRequest(t, api, http.MethodGet, path, testAccessToken, "", "", nil)
	assertAPIError(t, dir, http.StatusPreconditionFailed, "FAILED_PRECONDITION")

	// Looking up the current child traverses an ordinary file in the oldest
	// commit. That is not a missing tree: the child did not exist there.
	child := performSessionMessageRequest(t, api, http.MethodGet, path+"/child.txt", testAccessToken, "", "", nil)
	var childHistory RepositoryFileHistoryView
	decodeDataStatus(t, child, http.StatusOK, &childHistory)
	if childHistory.ScannedCommitCount != 3 || len(childHistory.Entries) != 2 ||
		childHistory.Entries[0].Change != "modified" || childHistory.Entries[1].Change != "added" ||
		childHistory.Entries[1].ObjectID != directory {
		t.Fatalf("unexpected child history: %+v", childHistory)
	}

	// Neither an unreadable historical subtree nor a missing ancestor blob
	// qualifies as a normal file-to-directory transition.
	for _, rev := range []string{directory + ":settings", first + ":settings"} {
		id := git("rev-parse", rev)
		obj := filepath.Join(root, ".git", "objects", id[:2], id[2:])
		held := filepath.Join(t.TempDir(), "held")
		if err := os.Rename(obj, held); err != nil {
			t.Fatal(err)
		}
		broken := performSessionMessageRequest(t, api, http.MethodGet, path+"/child.txt", testAccessToken, "", "", nil)
		assertAPIError(t, broken, http.StatusPreconditionFailed, "FAILED_PRECONDITION")
		if err := os.Rename(held, obj); err != nil {
			t.Fatal(err)
		}
	}

	git("rm", "-rq", "--", "settings")
	write("settings", "original content\n")
	restored := commit("restore original file")
	// Deleted files stay queryable even if a current ancestor is now a file.
	deleted := performSessionMessageRequest(t, api, http.MethodGet, path+"/child.txt", testAccessToken, "", "", nil)
	var deletedChild RepositoryFileHistoryView
	decodeDataStatus(t, deleted, http.StatusOK, &deletedChild)
	if deletedChild.ScannedCommitCount != 4 || len(deletedChild.Entries) != 3 ||
		deletedChild.Entries[0].Change != "deleted" || deletedChild.Entries[0].ObjectID != restored ||
		deletedChild.Entries[1].Change != "modified" || deletedChild.Entries[2].Change != "added" {
		t.Fatalf("unexpected deleted child history: %+v", deletedChild)
	}

	response := performSessionMessageRequest(t, api, http.MethodGet, path, testAccessToken, "", "", nil)
	var history RepositoryFileHistoryView
	decodeDataStatus(t, response, http.StatusOK, &history)
	if history.ScannedCommitCount != 4 || history.ReturnedEntryCount != 3 || len(history.Entries) != 3 ||
		history.Truncated || !history.MetadataOnly || !history.ReadOnly || history.FileContentIncluded {
		t.Fatalf("unexpected file history: %+v", history)
	}
	want := []struct{ hash, change, previous, current string }{
		{restored, "added", "", "regular"},
		{directory, "deleted", "regular", ""},
		{first, "added", "", "regular"},
	}
	for i, w := range want {
		got := history.Entries[i]
		if got.ObjectID != w.hash || got.Change != w.change || got.PreviousKind != w.previous || got.CurrentKind != w.current ||
			!got.ContentChanged || !got.ModeChanged {
			t.Errorf("entry %d: got %+v; want %+v", i, got, w)
		}
	}
}
