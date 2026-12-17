package sshlaunches

import (
	"go.laravel.com/web"

	"app/services"
	"app/support/api"
)

func Store(r *web.Request) *web.Response {
	id := r.PathValue("id")
	if !api.SSHIDPattern.MatchString(id) {
		return api.Fail(r, api.BadRequest("invalid ssh id"))
	}
	if err := services.From(r).SSH.Open(r, id); err != nil {
		return api.Fail(r, err)
	}
	return web.NoContent()
}
