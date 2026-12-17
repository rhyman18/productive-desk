package pomodoroactions

import (
	"net/http"
	"time"

	"go.laravel.com/web"

	"app/internal/pomodoro"
	"app/services"
	"app/support/api"
)

type input struct {
	Preset  int `json:"preset"`
	Minutes int `json:"minutes"`
}

func Store(r *web.Request) *web.Response {
	var body input
	if r.ContentLength != 0 {
		if err := api.Decode(r, &body); err != nil {
			return api.Fail(r, err)
		}
	}

	timer := services.From(r).Pomodoro
	var (
		v   pomodoro.View
		err error
	)
	switch r.PathValue("action") {
	case "toggle":
		v, err = timer.Toggle(r)
	case "extend":
		v, err = timer.Extend(r, time.Duration(body.Minutes)*time.Minute)
	case "skip":
		v, err = timer.Skip(r)
	case "reset":
		v, err = timer.Reset(r)
	case "preset":
		v, err = timer.SetPreset(r, body.Preset)
	default:
		return api.Fail(r, api.Error{Status: http.StatusNotFound, Msg: "unknown action"})
	}
	if err != nil {
		return api.Fail(r, err)
	}
	return api.OK(v)
}
