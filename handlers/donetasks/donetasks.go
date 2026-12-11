package donetasks

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/web"

	"app/internal/today"
	"app/services"
	"app/support/api"
)

const maxSearch = 200

func Index(r *web.Request) *web.Response {
	params := r.URL.Query()
	q := today.HistoryQuery{Search: strings.Join(strings.Fields(params.Get("q")), " "), Day: params.Get("day"), Page: 1}
	if utf8.RuneCountInString(q.Search) > maxSearch {
		return api.Fail(r, api.BadRequest("search is too long"))
	}
	if q.Day != "" {
		if _, err := time.Parse(time.DateOnly, q.Day); err != nil {
			return api.Fail(r, api.BadRequest("day must look like 2026-12-01"))
		}
	}
	if v := params.Get("page"); v != "" {
		page, err := strconv.Atoi(v)
		if err != nil || page < 1 {
			return api.Fail(r, api.BadRequest("page must be a positive number"))
		}
		q.Page = page
	}
	page, err := services.From(r).Today.History(r, q)
	if err != nil {
		return api.Fail(r, err)
	}
	return api.OK(page)
}

func Update(r *web.Request) *web.Response {
	id, err := taskID(r)
	if err != nil {
		return api.Fail(r, err)
	}
	var body struct {
		Text string `json:"text"`
	}
	if err := api.Decode(r, &body); err != nil {
		return api.Fail(r, err)
	}
	if err := services.From(r).Today.EditDone(r, id, body.Text); err != nil {
		return api.Fail(r, err)
	}
	return web.NoContent()
}

func Destroy(r *web.Request) *web.Response {
	id, err := taskID(r)
	if err != nil {
		return api.Fail(r, err)
	}
	if err := services.From(r).Today.RemoveDone(r, id); err != nil {
		return api.Fail(r, err)
	}
	return web.NoContent()
}

func taskID(r *web.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, api.BadRequest("invalid task id")
	}
	return id, nil
}
