package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createSshHostsTable(ctx context.Context) error {
	return schema.Create(ctx, "ssh_hosts", func(table *schema.Blueprint) {
		table.String("id").Primary()
		table.String("user")
		table.String("host")
		table.Integer("port")
		table.Integer("position")
		table.Timestamps()
	})
}
