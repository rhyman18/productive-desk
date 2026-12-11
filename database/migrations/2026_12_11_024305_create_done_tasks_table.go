package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createDoneTasksTable(ctx context.Context) error {
	return schema.Create(ctx, "done_tasks", func(table *schema.Blueprint) {
		table.ID()
		table.String("day")
		table.String("text")
		table.Timestamps()
	})
}
