package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createTodayListsTable(ctx context.Context) error {
	return schema.Create(ctx, "today_lists", func(table *schema.Blueprint) {
		table.ID()
		table.String("day")
		table.String("next")
		table.Timestamps()
	})
}
