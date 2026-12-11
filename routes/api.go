package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/state"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Get("/state", state.Show)
}
