package todaytasks

import (
	"log/slog"
	"net/http"

	"go.laravel.com/web"

	"app/internal/today"
	"app/services"
	"app/support/api"
)

type input struct {
	Index   int    `json:"index"`
	Text    string `json:"text"`
	NewText string `json:"newText"`
}

func Store(r *web.Request) *web.Response {
	var body input
	if err := api.Decode(r, &body); err != nil {
		return api.Fail(r, err)
	}
	if body.Index < 0 || body.Index > 500 || len(body.Text) > 1000 || len(body.NewText) > 1000 {
		return api.Fail(r, api.BadRequest("invalid task"))
	}
	needsTask := func() error {
		if body.Text == "" {
			return api.BadRequest("invalid task")
		}
		return nil
	}

	list := services.From(r).Today
	var (
		t   today.Today
		err error
	)
	switch op := r.PathValue("op"); op {
	case "toggle":
		if err = needsTask(); err == nil {
			t, err = list.Toggle(r, body.Index, body.Text)
		}
	case "edit":
		if err = needsTask(); err == nil {
			t, err = list.Edit(r, body.Index, body.Text, body.NewText)
		}
	case "delete":
		if err = needsTask(); err == nil {
			t, err = list.Remove(r, body.Index, body.Text)
		}
	case "add":
		t, err = list.Add(r, body.NewText)
	case "next":
		t, err = list.SetNext(r, body.NewText)
	case "promote":
		t, err = list.Promote(r)
	default:
		return api.Fail(r, api.Error{Status: http.StatusNotFound, Msg: "unknown action"})
	}
	if err != nil {
		return api.Fail(r, err)
	}
	slog.InfoContext(r, "today updated", "op", r.PathValue("op"), "tasks", len(t.Tasks))
	return api.OK(t)
}
