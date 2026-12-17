package home

import (
	"go.laravel.com/web"

	"app/services"
)

func Show(r *web.Request) *web.Response {
	return web.View("dashboard", map[string]string{"Token": services.From(r).Token}).
		WithHeader("Cache-Control", "no-store")
}
