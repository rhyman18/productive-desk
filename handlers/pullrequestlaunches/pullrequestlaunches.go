package pullrequestlaunches

import (
	"strconv"

	"go.laravel.com/web"

	"app/services"
	"app/support/api"
)

func Store(r *web.Request) *web.Response {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		return api.Fail(r, api.BadRequest("invalid pull request id"))
	}
	if err := services.From(r).Bitbucket.Open(r, r.PathValue("repo"), id); err != nil {
		return api.Fail(r, err)
	}
	return web.NoContent()
}
