package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/home"
)

func Bare(route *routing.Router, cfg *config.Config) {
	route.Get("/", home.Show)
}
