//go:build !windows

package credential

import "context"

// Migrate has no legacy system keychain on unsupported platforms.
func Migrate(ctx context.Context, _, _ string, publish func(Store) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return publish(NewSystemStore())
}
