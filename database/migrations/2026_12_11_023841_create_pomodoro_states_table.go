package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createPomodoroStatesTable(ctx context.Context) error {
	return schema.Create(ctx, "pomodoro_states", func(table *schema.Blueprint) {
		table.ID()
		table.Integer("preset")
		table.String("mode")
		table.String("status")
		table.BigInteger("total_ms")
		table.BigInteger("remaining_ms")
		table.Timestamp("ends_at").Nullable()
		table.Integer("sessions")
		table.String("day")
		table.Timestamps()
	})
}
