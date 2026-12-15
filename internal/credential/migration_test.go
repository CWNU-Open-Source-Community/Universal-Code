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
	err := migrate(ctx, prior, next, names, "chatgpt-session-first", "chatgpt-session-new", nil, func(s Store) error {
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
			err := migrate(ctx, prior, next, names, "", "", nil, func(s Store) error {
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

func TestKeepCurrentOnlyForApprovedAndUnchangedPair(t *testing.T) {
	for _, tc := range []string{"approved", "declined", "canceled", "changed-previous", "changed-current", "session", "publish-failed"} {
		t.Run(tc, func(t *testing.T) {
			ctx := t.Context()
			prior, next := NewMemoryStore(), NewMemoryStore()
			name := "provider"
			if tc == "session" {
				name = "chatgpt-session-office"
			}
			put := func(s Store, value string) {
				t.Helper()
				if err := s.Put(ctx, name, value); err != nil {
					t.Fatal(err)
				}
			}
			put(prior, "original-value")
			put(next, "current-value")
			if err := prior.Put(ctx, "other", "other-value"); err != nil {
				t.Fatal(err)
			}
			calls := 0
			confirm := func(got string) (bool, error) {
				calls++
				if got != name || tc == "session" {
					t.Fatal("unexpected decision")
				}
				switch tc {
				case "declined":
					return false, nil
				case "canceled":
					return false, context.Canceled
				case "changed-previous":
					put(prior, "changed-value")
				case "changed-current":
					put(next, "changed-value")
				}
				return true, nil
			}
			published := false
			err := migrate(ctx, prior, next, []string{"other", name}, name, name, confirm, func(Store) error {
				published = true
				if tc == "publish-failed" {
					return errors.New("failed to publish")
				}
				return nil
			})
			if (err == nil) != (tc == "approved") || published != (tc == "approved" || tc == "publish-failed") {
				t.Fatalf("incorrect publication: %t, %v", published, err)
			}
			if tc == "session" && calls != 0 || tc != "session" && calls != 1 {
				t.Fatalf("decision count: %d", calls)
			}
			if err != nil && strings.Contains(err.Error(), "-value") {
				t.Fatal("error contained a credential")
			}
			for which, s := range map[string]Store{"previous": prior, "current": next} {
				want := "current-value"
				if which == "previous" {
					want = "original-value"
				}
				if tc == "changed-"+which {
					want = "changed-value"
				}
				if got, found, err := s.Get(ctx, name); err != nil || !found || got != want {
					t.Fatalf("%s conflict value was replaced or removed", which)
				}
			}
			if tc == "approved" {
				if _, exists, err := prior.Get(ctx, "other"); err != nil || exists {
					t.Fatal("unrelated verified migration was skipped")
				}
				if got, ok, err := next.Get(ctx, "other"); err != nil || !ok || got != "other-value" {
					t.Fatal("other credential was not migrated")
				}
			}
		})
	}
}
