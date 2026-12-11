package adbconnections

import (
	"go.laravel.com/web"

	"app/services"
	"app/support/api"
)

type input struct {
	IP   string `json:"ip"`
	Port int    `json:"port"`
}

func Store(r *web.Request) *web.Response {
	var in input
	if err := api.Decode(r, &in); err != nil {
		return api.Fail(r, err)
	}
	if err := services.From(r).ADB.Connect(r, in.IP, in.Port); err != nil {
		return api.Fail(r, err)
	}
	return web.NoContent()
}
