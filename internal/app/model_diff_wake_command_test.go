package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/fileedit"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

func TestModelRouteFileReviewAndWakeCommandsUseDurableBoundaries(t *testing.T) {
	home := t.TempDir()
	t.Setenv("UNIVERSAL_CODE_HOME", home)
	output, stderr, code := executeTestCommand(t, "model", "set", "code", "mock/mock-code")
	if code != 0 || stderr != "" || !strings.Contains(output, "available: true") {
		t.Fatalf("model set output=%q stderr=%q code=%d", output, stderr, code)
	}

	st, err := store.Open(filepath.Join(home, "universal-code.db"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	workspace := store.WorkspaceRecord{ID: "workspace-cli-controls", Name: "cli-controls",
		RootPath: root, CreatedAt: time.Now().UTC()}
	if err := st.SaveWorkspace(t.Context(), workspace); err != nil {
		t.Fatal(err)
	}
	_, created, err := application.NewRunService(st).Create(t.Context(),
		application.CreateRunRequest{Goal: "exercise CLI controls", Profile: "code",
			WorkspaceID: workspace.ID, Budget: domain.Budget{MaxTurns: 4, MaxToolCalls: 4}})
	if err != nil {
		t.Fatal(err)
	}
	run, err := application.NewRunService(st).Start(t.Context(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.EnqueueOperatorSteering(t.Context(), domain.EnqueueOperatorSteeringRequest{
		RunID: run.ID, SessionID: run.SessionID, Content: "queued CLI wake input",
		OperationKey: "cli-wake-queue-0001", RequestedBy: "cli_test",
	}); err != nil {
		t.Fatal(err)
	}
	_, consumeCreated, err := application.NewRunService(st).Create(t.Context(),
		application.CreateRunRequest{Goal: "consume foreground CLI wake", Profile: "code",
			WorkspaceID: workspace.ID, Budget: domain.Budget{MaxTurns: 4, MaxToolCalls: 4}})
	if err != nil {
		t.Fatal(err)
	}
	consumeRun, err := application.NewRunService(st).Start(t.Context(), consumeCreated.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.EnqueueOperatorSteering(t.Context(), domain.EnqueueOperatorSteeringRequest{
		RunID: consumeRun.ID, SessionID: consumeRun.SessionID,
		Content:      "consume queued CLI wake input",
		OperationKey: "cli-wake-consume-queue-0001", RequestedBy: "cli_test",
	}); err != nil {
		t.Fatal(err)
	}
	edit, err := fileedit.NewManager(st).Propose(t.Context(), fileedit.Proposal{
		SessionID: run.SessionID, WorkspaceID: workspace.ID, WorkspaceRoot: root,
		Path: "review-only.txt", ProposedText: "do not write during review\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	output, stderr, code = executeTestCommand(t, "edit", "review-approve", run.ID, edit.ID)
	if code != 0 || stderr != "" || !strings.Contains(output, "file_written: false") ||
		!strings.Contains(output, "approved") {
		t.Fatalf("edit review output=%q stderr=%q code=%d", output, stderr, code)
	}
	if _, err := os.Stat(filepath.Join(root, "review-only.txt")); !os.IsNotExist(err) {
		t.Fatalf("CLI review wrote the file: %v", err)
	}
	output, stderr, code = executeTestCommand(t, "edit", "apply", run.ID, edit.ID,
		"--operation-key", "cli-file-apply-0001")
	if code != 0 || stderr != "" || !strings.Contains(output, "file_written: true") ||
		!strings.Contains(output, "policy_rechecked: true") {
		t.Fatalf("edit apply output=%q stderr=%q code=%d", output, stderr, code)
	}
	written, err := os.ReadFile(filepath.Join(root, "review-only.txt"))
	if err != nil || string(written) != "do not write during review\n" {
		t.Fatalf("CLI apply wrote %q err=%v", written, err)
	}
	checkpointStore, err := store.Open(filepath.Join(home, "universal-code.db"))
	if err != nil {
		t.Fatal(err)
	}
	transactions, err := checkpointStore.ListWorkspaceCheckpointTransactions(
		t.Context(), run.ID, 10)
	closeErr := checkpointStore.Close()
	if err != nil || closeErr != nil || len(transactions) != 1 ||
		transactions[0].Kind != "file_tool" || transactions[0].Status != "completed" ||
		transactions[0].BeforeCheckpointID == "" || transactions[0].AfterCheckpointID == "" {
		t.Fatalf("CLI apply checkpoint transaction=%+v err=%v close=%v",
			transactions, err, closeErr)
	}

	output, stderr, code = executeTestCommand(t, "run", "wake", "schedule", run.ID,
		"--operation-key", "cli-wake-schedule-0001")
	if code != 0 || stderr != "" || !strings.Contains(output, "status: queued") ||
		!strings.Contains(output, "background_loop_enabled: false") {
		t.Fatalf("wake schedule output=%q stderr=%q code=%d", output, stderr, code)
	}
	output, stderr, code = executeTestCommand(t, "run", "wake", "cancel", run.ID,
		"--operation-key", "cli-wake-cancel-0001")
	if code != 0 || stderr != "" || !strings.Contains(output, "status: cancelled") {
		t.Fatalf("wake cancel output=%q stderr=%q code=%d", output, stderr, code)
	}
	output, stderr, code = executeTestCommand(t, "run", "wake", "schedule", consumeRun.ID,
		"--operation-key", "cli-wake-consume-schedule-0001")
	if code != 0 || stderr != "" || !strings.Contains(output, "status: queued") {
		t.Fatalf("consumable wake schedule output=%q stderr=%q code=%d", output, stderr, code)
	}
	output, stderr, code = executeTestCommand(t, "run", "wake", "consume", consumeRun.ID,
		"--max-steps", "1")
	if code != 0 || stderr != "" || !strings.Contains(output, "status: completed") ||
		!strings.Contains(output, "consumption_status: completed") ||
		!strings.Contains(output, "background_loop_enabled: false") {
		t.Fatalf("wake consume output=%q stderr=%q code=%d", output, stderr, code)
	}
}
