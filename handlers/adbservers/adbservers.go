package adbservers

import (
	"go.laravel.com/web"

	"app/services"
	"app/support/api"
)

// Store asks Terminal to start the adb server; deskd never starts it itself.
func Store(r *web.Request) *web.Response {
	if err := services.From(r).ADB.StartServer(r); err != nil {
		return api.Fail(r, err)
	}
	return web.NoContent()
}
