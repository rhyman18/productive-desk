package state

import (
	"go.laravel.com/web"

	"app/services"
	"app/support/api"
)

func Show(r *web.Request) *web.Response {
	return api.OK(services.From(r).Dashboard.State(r))
}
