package donelaunches

import (
	"go.laravel.com/web"

	"app/services"
	"app/support/api"
)

func Store(r *web.Request) *web.Response {
	if err := services.From(r).Today.OpenDone(r); err != nil {
		return api.Fail(r, err)
	}
	return web.NoContent()
}
