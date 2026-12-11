package calendarevents

import (
	"context"
	"net/http"
	"regexp"
	"time"

	"go.laravel.com/web"

	"app/internal/calendar"
	"app/services"
	"app/support/api"
)

var idPattern = regexp.MustCompile(`^[A-Za-z0-9_@.\-]{1,1000}$`)

const timeout = 20 * time.Second

func Store(r *web.Request) *web.Response {
	var in calendar.EventInput
	if err := api.Decode(r, &in); err != nil {
		return api.Fail(r, err)
	}
	ctx, cancel := context.WithTimeout(r, timeout)
	defer cancel()
	ev, err := services.From(r).Calendar.Create(ctx, in)
	if err != nil {
		return api.Fail(r, err)
	}
	return api.JSON(ev, http.StatusCreated)
}

func Update(r *web.Request) *web.Response {
	id := r.PathValue("id")
	if !idPattern.MatchString(id) {
		return api.Fail(r, api.BadRequest("invalid event id"))
	}
	var in calendar.EventInput
	if err := api.Decode(r, &in); err != nil {
		return api.Fail(r, err)
	}
	ctx, cancel := context.WithTimeout(r, timeout)
	defer cancel()
	ev, err := services.From(r).Calendar.Update(ctx, id, in)
	if err != nil {
		return api.Fail(r, err)
	}
	return api.OK(ev)
}

func Destroy(r *web.Request) *web.Response {
	id := r.PathValue("id")
	if !idPattern.MatchString(id) {
		return api.Fail(r, api.BadRequest("invalid event id"))
	}
	ctx, cancel := context.WithTimeout(r, timeout)
	defer cancel()
	if err := services.From(r).Calendar.Delete(ctx, id); err != nil {
		return api.Fail(r, err)
	}
	return web.NoContent()
}
