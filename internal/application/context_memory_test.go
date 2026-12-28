package application_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"io"
	"reflect"
	"strings"

	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/contextmgr"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

func TestContextMemoryServiceRequiresWorkspaceAndDeletesExplicitly(t *testing.T) {
	ctx := context.Background()
	state, err := store.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	workspace := store.WorkspaceRecord{ID: "workspace-context-memory", Name: "context-memory",
		RootPath: t.TempDir(), CreatedAt: time.Now().UTC()}
	if err := state.SaveWorkspace(ctx, workspace); err != nil {
		t.Fatal(err)
	}
	service := application.NewContextMemoryService(state)
	memory, err := service.Create(ctx, contextmgr.CreateMemoryRequest{
		Scope: contextmgr.MemoryScopeProject, ScopeID: workspace.ID,
		Title: "Build preference", Content: "Run the package tests first.",
		RequestedBy: "desktop_operator",
	})
	if err != nil {
		t.Fatal(err)
	}
	if memory.ID == "" || memory.Version != 1 {
		t.Fatalf("unexpected memory: %#v", memory)
	}
	if _, err := service.Create(ctx, contextmgr.CreateMemoryRequest{
		Scope: contextmgr.MemoryScopeProject, ScopeID: "missing-workspace",
		Title: "Invalid", Content: "Never store this.", RequestedBy: "desktop_operator",
	}); err == nil {
		t.Fatal("memory for a missing Workspace was accepted")
	}
	items, err := service.List(ctx, contextmgr.MemoryFilter{
		Scope: contextmgr.MemoryScopeProject, ScopeID: workspace.ID,
	})
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%#v err=%v", items, err)
	}
	exported, err := service.Export(ctx, contextmgr.MemoryFilter{
		Scope: contextmgr.MemoryScopeProject, ScopeID: workspace.ID,
	})
	if err != nil || exported.CapabilityGrant || len(exported.Items) != 1 {
		t.Fatalf("export=%#v err=%v", exported, err)
	}
	if _, err := service.Delete(ctx, memory.ID, memory.Version, "model"); err == nil {
		t.Fatal("model-triggered delete was accepted")
	}
	deleted, err := service.Delete(ctx, memory.ID, memory.Version, "desktop_operator")
	if err != nil || !deleted {
		t.Fatalf("deleted=%t err=%v", deleted, err)
	}
}

func TestContextMemoryExportDoesNotLoseTheOldestListPage(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(filepath.Join(t.TempDir(), "export.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := application.NewContextMemoryService(st)
	scope := contextmgr.MemoryFilter{Scope: contextmgr.MemoryScopeUser, ScopeID: contextmgr.LocalUserMemoryScope}
	now := time.Now().UTC().Add(-time.Hour)
	for i := 0; i < 503; i++ {
		m, err := contextmgr.PrepareMemory(contextmgr.CreateMemoryRequest{ID: fmt.Sprintf("memory-history-%03d", i), Scope: scope.Scope, ScopeID: scope.ScopeID, Title: "日本語と quotes", Content: "first\nsecond", RequestedBy: "cli_operator", ExplicitOperator: true}, now)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			m.Status = contextmgr.MemoryStatusDisabled
		}
		if i == 1 {
			expiration := now.Add(time.Minute)
			m.RetentionUntil = &expiration
		}
		if err := st.CreateContextMemory(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	result, err := svc.Export(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Items) != 503 || result.Items[0].ID != "memory-history-502" || result.Items[501].RetentionUntil == nil || result.Items[502].Status != contextmgr.MemoryStatusDisabled || result.CapabilityGrant {
		t.Fatalf("incomplete export: %d items", len(result.Items))
	}
	var stdout bytes.Buffer
	if err := svc.WriteExportJSON(ctx, scope, &stdout); err != nil {
		t.Fatal(err)
	}
	var got application.ContextMemoryExport
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	got.ExportedAt = result.ExportedAt
	if !reflect.DeepEqual(result, got) {
		t.Fatal("streamed JSON differs from complete scope")
	}
	scope.Limit = 2
	if result, err := svc.Export(ctx, scope); err == nil || len(result.Items) != 0 {
		t.Fatal("explicit limit silently produced a partial backup")
	}
}

type repeatedMemoryExport struct {
	application.ContextMemoryStore
	count int
}

func (f repeatedMemoryExport) WalkContextMemoryExport(ctx context.Context, filter contextmgr.MemoryFilter, visit func(contextmgr.Memory) error) error {
	m := contextmgr.Memory{Content: strings.Repeat("a", contextmgr.MaxMemoryContentBytes)}
	for range f.count {
		if err := visit(m); err != nil {
			return err
		}
	}
	return nil
}

func TestContextMemoryExportTooLargeCanStreamAndFailedWriterIsReported(t *testing.T) {
	scope := contextmgr.MemoryFilter{Scope: contextmgr.MemoryScopeUser, ScopeID: contextmgr.LocalUserMemoryScope}
	svc := application.NewContextMemoryService(repeatedMemoryExport{count: 480})
	if got, err := svc.Export(t.Context(), scope); apperror.CodeOf(err) != apperror.CodeResourceExhausted || got.Items != nil {
		t.Fatal("interactive export did not reject oversized scope without partial data", err)
	}
	if err := svc.WriteExportJSON(t.Context(), scope, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := svc.WriteExportJSON(t.Context(), scope, closedExportWriter{}); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
}

type closedExportWriter struct{}

func (closedExportWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
