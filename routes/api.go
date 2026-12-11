package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/applaunches"
	"app/handlers/folderlaunches"
	"app/handlers/pomodoroactions"
	"app/handlers/projectlaunches"
	"app/handlers/state"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Get("/state", state.Show)
	route.Post("/pomodoro/{action}", pomodoroactions.Store)
	route.Post("/open/app/{id}", applaunches.Store)
	route.Post("/open/folder/{id}", folderlaunches.Store)
	route.Post("/open/project/{name}", projectlaunches.Store)
}
