package applaunches

import (
	"go.laravel.com/web"

	"app/services"
	"app/support/api"
)

func Store(r *web.Request) *web.Response {
	id := r.PathValue("id")
	if !api.IDPattern.MatchString(id) {
		return api.Fail(r, api.BadRequest("invalid app id"))
	}
	if err := services.From(r).Apps.OpenApp(r, id); err != nil {
		return api.Fail(r, err)
	}
	return web.NoContent()
}
