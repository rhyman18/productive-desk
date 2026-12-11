package donetasks

import (
	"go.laravel.com/web"

	"app/internal/today"
	"app/services"
	"app/support/api"
)

func Index(r *web.Request) *web.Response {
	days, err := services.From(r).Today.History(r)
	if err != nil {
		return api.Fail(r, err)
	}
	return api.OK(map[string][]today.Day{"days": days})
}
