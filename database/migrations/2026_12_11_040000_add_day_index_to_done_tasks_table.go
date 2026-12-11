package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addDayIndexToDoneTasksTable(ctx context.Context) error {
	return schema.Alter(ctx, "done_tasks", func(table *schema.Blueprint) {
		table.Index("day")
	})
}
