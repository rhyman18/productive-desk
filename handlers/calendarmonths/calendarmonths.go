package calendarmonths

import (
	"context"
	"time"

	"go.laravel.com/web"

	"app/services"
	"app/support/api"
)

// Show returns the month grid for ?month=YYYY-MM, or the current month.
func Show(r *web.Request) *web.Response {
	now := time.Now()
	year, month := now.Year(), now.Month()
	if v := r.URL.Query().Get("month"); v != "" {
		t, err := time.ParseInLocation("2006-01", v, time.Local)
		if err != nil || t.Year() < 2000 || t.Year() > 2100 {
			return api.Fail(r, api.BadRequest("month must look like 2026-11"))
		}
		year, month = t.Year(), t.Month()
	}
	ctx, cancel := context.WithTimeout(r, 25*time.Second)
	defer cancel()
	return api.OK(services.From(r).Calendar.Month(ctx, year, month))
}
