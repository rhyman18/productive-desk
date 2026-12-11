package bootstrap

import (
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"

	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/jobs"
	"app/listeners"
	"app/routes"
	"app/services"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			API:    routes.API,
			Health: "/up",
		},

		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,

		Commands:  commands.All,
		Schedule:  commands.Schedule,
		Listeners: listeners.All,
		Jobs:      jobs.All,

		Services: laravel.BuildServices(services.New),
	}
}
