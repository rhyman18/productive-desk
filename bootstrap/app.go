package bootstrap

import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/middleware"

	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/jobs"
	"app/listeners"
	"app/resources"
	"app/routes"
	"app/services"
	"app/support/api"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			API:    routes.API,
			Bare:   routes.Bare,
			Health: "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Remove(
				middleware.SecurityHeaders{},
				middleware.TrustHosts{},
				middleware.HandleCORS{},
				middleware.SpoofMethods{},
				middleware.TrimStrings{},
				middleware.ConvertEmptyStrings{},
			)
			m.Global.Prepend(api.AccessLog{}, api.Headers{}, api.HostGuard{Port: cfg.Server.Port})
			m.API.Append(api.Guard{Port: cfg.Server.Port})
		},
		Register: func(app *laravel.Registrar) error {
			_, err := services.Load(app.Env())
			return err
		},
		Views: resources.Views,

		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,

		Commands:  commands.All,
		Schedule:  commands.Schedule,
		Listeners: listeners.All,
		Jobs:      jobs.All,

		Services: laravel.BuildServices(services.New),
		Ticks:    services.Ticks,
	}
}
