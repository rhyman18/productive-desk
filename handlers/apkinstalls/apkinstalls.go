package apkinstalls

import (
	"go.laravel.com/web"

	"app/services"
	"app/support/api"
)

func Store(r *web.Request) *web.Response {
	if err := services.From(r).ADB.InstallAPK(r); err != nil {
		return api.Fail(r, err)
	}
	return web.NoContent()
}
