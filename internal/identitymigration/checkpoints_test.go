package identitymigration

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/identitymigration/homepath"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/workspacecheckpoint"
)

func TestUpgradePreservesCheckpointUndoRedo(t *testing.T) {
	for _, location := range []string{"external", "inside-home", "inside-home-then-move"} {
		t.Run(location, func(t *testing.T) {
			ctx := t.Context()
			old, home := testPaths(t)
			root := t.TempDir()
			if location != "external" {
				root = filepath.Join(old, "chats", "example")
			}
			file := filepath.Join(root, "example.txt")
			write(t, file, []byte("before"))
			// Imported workspaces use the canonical path, even if the profile
			// itself was opened through an 8.3 alias.
			root, err := filepath.EvalSymlinks(root)
			if err != nil {
				t.Fatal(err)
			}
			st, err := store.Open(filepath.Join(old, oldDatabase))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			storeID := st.DataStoreID()
			ws := store.WorkspaceRecord{ID: "ws-example", Name: "example", RootPath: root}
			if err := st.SaveWorkspace(ctx, ws); err != nil {
				t.Fatal(err)
			}
			mission, run, err := application.NewRunService(st).Create(ctx, application.CreateRunRequest{
				Goal: "check migration", Profile: "code", WorkspaceID: ws.ID,
				Budget: domain.Budget{MaxTurns: 4, MaxTokens: 1000, MaxToolCalls: 8}})
			if err != nil {
				t.Fatal(err)
			}
			capture := func(id string) workspacecheckpoint.Snapshot {
				t.Helper()
				snapshot, err := workspacecheckpoint.Capture(ctx, workspacecheckpoint.CaptureRequest{
					ID: id, RunID: run.ID, MissionID: mission.ID, SessionID: run.SessionID, WorkspaceID: ws.ID,
					WorkspaceRoot: root, Trigger: workspacecheckpoint.TriggerFileTool,
					Phase: workspacecheckpoint.PhaseBefore, TriggerReceiptID: "receipt-" + id})
				if err != nil {
					t.Fatal(err)
				}
				return snapshot
			}
			for _, id := range []string{"before", "after"} {
				write(t, file, []byte(id))
				if _, _, err := st.CreateWorkspaceCheckpoint(ctx, capture(id)); err != nil {
					t.Fatal(err)
				}
			}
			if err := st.Close(); err != nil {
				t.Fatal(err)
			}

			parent := filepath.Dir(home)
			want := home
			if location != "external" {
				want = old
			}
			for attempt := 1; attempt <= 2; attempt++ {
				home, err = prepare(ctx, homepath.Default(parent), true, testKeys)
				if err != nil {
					t.Fatal(err)
				}
				if home != want || homepath.Default(parent) != want {
					t.Fatalf("startup %d selected %q, want %q", attempt, home, want)
				}
			}
			if _, err := os.Lstat(filepath.Join(old, oldDatabase)); !os.IsNotExist(err) {
				t.Fatalf("previous database still present: %v", err)
			}
			if location == "inside-home-then-move" {
				t.Setenv("UNIVERSAL_CODE_HOME", "")
				profile := Profile{UserRoot: parent, Home: home}
				if err := profile.Schedule(ctx, t.TempDir(), ""); err != nil {
					t.Fatal(err)
				}
				home, err = profile.ApplyScheduled(ctx)
				if err != nil {
					t.Fatal(err)
				}
			}
			reopened, err := store.Open(filepath.Join(home, DatabaseName))
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			if storeID == "" || reopened.DataStoreID() != storeID {
				t.Fatal("checkpoint migration changed the recovery namespace")
			}
			before, err := reopened.GetWorkspaceCheckpointSnapshot(ctx, "before")
			if err != nil {
				t.Fatal(err)
			}
			after, err := reopened.GetWorkspaceCheckpointSnapshot(ctx, "after")
			if err != nil {
				t.Fatal(err)
			}
			restore := func(from, to workspacecheckpoint.Snapshot) {
				t.Helper()
				id := to.Checkpoint.ID
				if _, err := workspacecheckpoint.ApplyRestore(ctx, root, from, to, capture("observed-"+id)); err != nil {
					t.Fatalf("restore %s: %v", id, err)
				}
				if data, err := os.ReadFile(file); err != nil || string(data) != id {
					t.Fatalf("restore %s read %q: %v", id, data, err)
				}
			}
			restore(after, before)
			restore(before, after)
		})
	}
}
