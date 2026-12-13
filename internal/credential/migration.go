package credential

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
)

// Provider, Git and MCP names are global. ChatGPT keys are scoped to a
// directory. Each Home must migrate its own key when its files are moved.
func migrate(ctx context.Context, prior, next Store, names []string, session, newSession string, publish func(Store) error) error {
	type entry struct {
		from, to string
		digest   [sha256.Size]byte
	}
	var plan []entry
	for _, name := range names {
		to := name
		if strings.HasPrefix(strings.ToLower(name), "chatgpt-session-") {
			if !strings.EqualFold(name, session) {
				continue
			}
			to = newSession
		}
		value, found, err := prior.Get(ctx, name)
		if err != nil || !found {
			return errors.Join(errors.New("cannot read previous credential"), err)
		}
		current, exists, err := next.Get(ctx, to)
		if err != nil {
			return err
		}
		if exists && current != value {
			return fmt.Errorf("credential %q already exists with a different value in Universal-Code", to)
		}
		plan = append(plan, entry{name, to, sha256.Sum256([]byte(value))})
	}
	// A failed or interrupted copy can be retried. Do not overwrite a
	// concurrent change or delete the only copy of an unverified secret.
	for _, item := range plan {
		value, found, err := prior.Get(ctx, item.from)
		if err != nil || !found || sha256.Sum256([]byte(value)) != item.digest {
			return errors.Join(errors.New("previous credential changed during migration"), err)
		}
		current, exists, err := next.Get(ctx, item.to)
		if err != nil {
			return err
		}
		if !exists {
			if err := next.Put(ctx, item.to, value); err != nil {
				return err
			}
			current, exists, err = next.Get(ctx, item.to)
		}
		if err != nil || !exists || current != value {
			return errors.Join(errors.New("cannot verify migrated credential"), err)
		}
	}
	if err := publish(next); err != nil {
		return err
	}
	for _, item := range plan {
		old, found, err := prior.Get(ctx, item.from)
		if err != nil {
			return err
		}
		if !found {
			continue
		}
		value, exists, err := next.Get(ctx, item.to)
		if err != nil || !exists || old != value || sha256.Sum256([]byte(value)) != item.digest {
			return errors.Join(errors.New("credential changed during migration; original retained"), err)
		}
		if err := prior.Delete(ctx, item.from); err != nil {
			return fmt.Errorf("remove verified previous credential: %w", err)
		}
	}
	return nil
}
