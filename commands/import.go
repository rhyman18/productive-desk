package commands

import (
	"context"
	"flag"

	"go.laravel.com/console"

	"app/internal/legacyimport"
	"app/services"
)

// Import copies the file-based deskd state in DESK_HOME into the database, once.
type Import struct{ force bool }

func (*Import) Name() string { return "import" }
func (*Import) Description() string {
	return "Import the legacy deskd state files from DESK_HOME into the database"
}

func (i *Import) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&i.force, "force", false, "replace data that is already in the database")
}

func (i *Import) Run(ctx context.Context, c *console.Console) error {
	results, err := legacyimport.Run(ctx, services.From(ctx).Dir, i.force)
	for _, r := range results {
		c.Linef("  %-13s %s", r.Source, r.Detail)
	}
	if err != nil {
		return err
	}
	c.Success("Import finished. The source files were not changed.")
	return nil
}
