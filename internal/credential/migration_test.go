package credential

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestMigrateGlobalAndHomeScopedCredentials(t *testing.T) {
	ctx := t.Context()
	prior, next := NewMemoryStore(), NewMemoryStore()
	names := []string{"provider", "unrecognized-name", "mcp", "chatgpt-session-first", "chatgpt-session-second"}
	for _, name := range names {
		if err := prior.Put(ctx, name, "opaque-"+name); err != nil {
			t.Fatal(err)
		}
	}
	if err := next.Put(ctx, "provider", "opaque-provider"); err != nil {
		t.Fatal(err)
	}
	err := migrate(ctx, prior, next, names, "chatgpt-session-first", "chatgpt-session-new", func(s Store) error {
		for _, name := range names {
			if _, found, err := prior.Get(ctx, name); err != nil || !found {
				t.Fatalf("original removed before publication: %s", name)
			}
		}
		if got, ok, err := s.Get(ctx, "chatgpt-session-new"); err != nil || !ok || got != "opaque-chatgpt-session-first" {
			t.Fatal("incorrect session key mapping")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		remaining := name == "chatgpt-session-second"
		if _, found, err := prior.Get(ctx, name); err != nil || found != remaining {
			t.Fatalf("unexpected prior entry state for %s", name)
		}
		if name == "chatgpt-session-first" {
			continue
		}
		if got, found, err := next.Get(ctx, name); err != nil || found == remaining || found && got != "opaque-"+name {
			t.Fatalf("unexpected destination entry state for %s", name)
		}
	}
}

type corruptingStore struct{ Store }

func (s corruptingStore) Put(ctx context.Context, name, _ string) error {
	return s.Store.Put(ctx, name, "wrong-value")
}

func TestMigrateKeepsOriginalsOnFailure(t *testing.T) {
	for _, scenario := range []string{"conflict", "readback", "publish", "drift"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := t.Context()
			prior := NewMemoryStore()
			var next Store = NewMemoryStore()
			names := []string{"first", "second"}
			for _, name := range names {
				if err := prior.Put(ctx, name, "sensitive-previous"); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "conflict" {
				if err := next.Put(ctx, "second", "sensitive-existing"); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "readback" {
				next = corruptingStore{next}
			}
			err := migrate(ctx, prior, next, names, "", "", func(s Store) error {
				if scenario == "publish" {
					return errors.New("injected filesystem failure")
				}
				if scenario == "drift" {
					return s.Put(ctx, "first", "changed")
				}
				t.Fatal("published after failed migration")
				return nil
			})
			if err == nil || strings.Contains(err.Error(), "sensitive-") {
				t.Fatal("missing or unsafe migration error")
			}
			for _, name := range names {
				if got, found, err := prior.Get(ctx, name); err != nil || !found || got != "sensitive-previous" {
					t.Fatal("previous credential lost")
				}
			}
			if scenario == "conflict" {
				if _, found, _ := next.Get(ctx, "first"); found {
					t.Fatal("partially copied after preflight conflict")
				}
				if got, _, _ := next.Get(ctx, "second"); got != "sensitive-existing" {
					t.Fatal("destination overwritten")
				}
			}
		})
	}
}
