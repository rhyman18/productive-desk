package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func dropSshHostsTable(ctx context.Context) error {
	return schema.Drop(ctx, "ssh_hosts")
}
