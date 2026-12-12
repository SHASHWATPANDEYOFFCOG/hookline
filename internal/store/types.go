package store

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// enumTypes are Hookline's PostgreSQL enums. pgx needs them (and their array types)
// registered per connection to encode/decode values such as task_status[].
var enumTypes = []string{"member_role", "endpoint_status", "task_status", "attempt_outcome", "replay_state"}

// RegisterTypes loads the enum and enum-array types into a connection's type map.
func RegisterTypes(ctx context.Context, conn *pgx.Conn) error {
	for _, name := range enumTypes {
		for _, n := range []string{name, "_" + name} {
			t, err := conn.LoadType(ctx, n)
			if err != nil {
				return err
			}
			conn.TypeMap().RegisterType(t)
		}
	}
	return nil
}

// ConfigurePool installs RegisterTypes as the pool's AfterConnect hook.
func ConfigurePool(pc *pgxpool.Config) {
	prev := pc.AfterConnect
	pc.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		if prev != nil {
			if err := prev(ctx, c); err != nil {
				return err
			}
		}
		return RegisterTypes(ctx, c)
	}
}
