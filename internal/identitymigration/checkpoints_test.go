package identitymigration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/workspacecheckpoint"
)

func TestUpgradePreservesCheckpointUndoRedo(t *testing.T) {
	for _, location := range []string{"external", "inside-home"} {
		t.Run(location, func(t *testing.T) {
			ctx := t.Context()
			old, home := testPaths(t)
			root := t.TempDir()
			if location == "inside-home" {
				root = filepath.Join(old, "chats", "example")
			}
			file := filepath.Join(root, "example.txt")
			write(t, file, []byte("before"))
			st, err := store.Open(filepath.Join(old, oldDatabase))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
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

			if location == "inside-home" {
				if err := prepare(ctx, home, true, testKeys); err == nil || !strings.Contains(err.Error(), "UNIVERSAL_CODE_HOME") {
					t.Fatalf("moving a checkpoint root should require in-place migration: %v", err)
				}
				home = old
			}
			if err := prepare(ctx, home, location == "external", testKeys); err != nil {
				t.Fatal(err)
			}
			reopened, err := store.Open(filepath.Join(home, DatabaseName))
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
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
