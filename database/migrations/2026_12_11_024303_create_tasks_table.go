package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createTasksTable(ctx context.Context) error {
	return schema.Create(ctx, "tasks", func(table *schema.Blueprint) {
		table.ID()
		table.Integer("position")
		table.String("text")
		table.Boolean("done")
		table.Timestamps()
	})
}
