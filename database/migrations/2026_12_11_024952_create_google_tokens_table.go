package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createGoogleTokensTable(ctx context.Context) error {
	return schema.Create(ctx, "google_tokens", func(table *schema.Blueprint) {
		table.ID()
		table.Text("access_token")
		table.Text("refresh_token")
		table.String("token_type")
		table.Text("scope")
		table.Timestamp("expiry").Nullable()
		table.Timestamps()
	})
}
