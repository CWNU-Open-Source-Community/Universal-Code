package workspace

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
	"os"
	"path/filepath"
	"testing"
)

func TestManagedNamesDoNotAliasUnrelatedWorkspaces(t *testing.T) {
	home := t.TempDir()
	st, err := store.Open(filepath.Join(home, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := NewManager(home, st)
	ctx := context.Background()
	seen := map[string]bool{}
	paths := map[string]bool{}
	for _, name := range []string{"workspace", "课程笔记", "设计稿", "v2", "课程 v2", "设计 v2", "!!!"} {
		got, err := m.Init(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		again, err := m.Ensure(ctx, name)
		if err != nil || again.ID != got.ID || again.RootPath != got.RootPath {
			t.Fatalf("repeat %q: %+v %v", name, again, err)
		}
		if got.Name != name || seen[got.ID] || paths[got.RootPath] {
			t.Fatalf("different name %q shares identity or path: %+v", name, got)
		}
		seen[got.ID] = true
		paths[got.RootPath] = true
		if err := os.WriteFile(filepath.Join(got.RootPath, "unique.txt"), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"workspace", "课程笔记", "设计稿", "v2", "课程 v2", "设计 v2", "!!!"} {
		got, err := m.Ensure(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(got.RootPath, "unique.txt"))
		if err != nil || string(b) != name {
			t.Fatalf("project contents mixed: %q became %q (%v)", name, b, err)
		}
	}
}
func TestManagedInitResolvesExactImportedNameBeforeLegacyAlias(t *testing.T) {
	home := t.TempDir()
	st, err := store.Open(filepath.Join(home, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := NewManager(home, st)
	ctx := context.Background()
	alias, err := m.Init(ctx, "Research Notes")
	if err != nil {
		t.Fatal(err)
	}
	imported, err := m.ImportNamed(ctx, t.TempDir(), "Research Notes")
	if err != nil {
		t.Fatal(err)
	}
	selected, err := m.Ensure(ctx, "Research Notes")
	if err != nil || selected.ID != imported.ID {
		t.Fatalf("exact name selected %q, want %q: %v", selected.ID, imported.ID, err)
	}
	old, err := m.Ensure(ctx, "research-notes")
	if err != nil || old.ID != alias.ID {
		t.Fatal("legacy ASCII name no longer selectable", old, err)
	}
}

func TestManagedNameNamespacesCannotCollide(t *testing.T) {
	const name = "课程"
	digest := sha256.Sum256([]byte(name))
	oldCompatibleName := fmt.Sprintf("named-%x", digest[:16])
	for _, order := range [][]string{{name, oldCompatibleName}, {oldCompatibleName, name}} {
		t.Run(order[0], func(t *testing.T) {
			h := t.TempDir()
			st, err := store.Open(filepath.Join(h, "state.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			m := NewManager(h, st)
			first, err := m.Init(t.Context(), order[0])
			if err != nil {
				t.Fatal(err)
			}
			second, err := m.Init(t.Context(), order[1])
			if err != nil {
				t.Fatal(err)
			}
			if first.ID == second.ID || first.RootPath == second.RootPath {
				t.Fatalf("storage identities aliased: %+v, %+v", first, second)
			}
			for _, w := range []struct{ name, id string }{{order[0], first.ID}, {order[1], second.ID}} {
				got, err := LookupByName(t.Context(), st, w.name)
				if err != nil || got.ID != w.id {
					t.Fatalf("read back %q: %q / %v", w.name, got.ID, err)
				}
			}
		})
	}
}
