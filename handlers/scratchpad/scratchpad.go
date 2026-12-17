package scratchpad

import (
	"go.laravel.com/web"

	"app/services"
	"app/support/api"
)

type input struct {
	Text    string `json:"text"`
	Version string `json:"version"`
}

func Show(r *web.Request) *web.Response {
	note, err := services.From(r).Scratch.Read(r)
	if err != nil {
		return api.Fail(r, err)
	}
	return api.OK(note)
}

func Update(r *web.Request) *web.Response {
	var body input
	if err := api.Decode(r, &body); err != nil {
		return api.Fail(r, err)
	}
	note, err := services.From(r).Scratch.Write(r, body.Text, body.Version)
	if err != nil {
		return api.Fail(r, err)
	}
	return api.OK(note)
}
