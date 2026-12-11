package feature_test

import (
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/internal/today"
	"app/models"
	"app/tests"
)

func TestTodayTasks(t *testing.T) {
	client := tests.New(t)
	tests.FakeMac(client)
	post := func(op, body string) *webtest.Response {
		return tests.Do(client, "POST", "/api/today/"+op, body, sameOrigin)
	}

	tests.Do(client, "GET", "/api/state", "", nil).AssertOK().
		AssertJSONCount("today.tasks", 3).AssertJSONPath("today.tasks.0.text", "Prioritas 1").AssertJSONPath("today.next", "")

	post("delete", `{"index":2,"text":"Prioritas 3"}`).AssertOK()
	post("delete", `{"index":1,"text":"Prioritas 2"}`).AssertOK().AssertJSONCount("tasks", 1)
	post("edit", `{"index":0,"text":"Prioritas 1","newText":" First \n task "}`).AssertOK().AssertJSONPath("tasks.0.text", "First task")
	post("toggle", `{"index":0,"text":"Changed"}`).AssertConflict().AssertExactJSON(map[string]string{"error": "task changed, refresh and try again"})
	post("toggle", `{"index":0,"text":"First task"}`).AssertOK().AssertJSONPath("tasks.0.done", true)
	post("toggle", `{"index":0,"text":"x","extra":1}`).AssertBadRequest()
	post("add", `{"newText":"Second task"}`).AssertOK().AssertJSONPath("tasks.1.index", float64(1))
	post("add", `{"newText":"   "}`).AssertBadRequest().AssertExactJSON(map[string]string{"error": "task text must be 1-200 characters"})
	post("add", `{"newText":"`+strings.Repeat("é", 201)+`"}`).AssertBadRequest()
	post("next", `{"newText":"ship it"}`).AssertOK().AssertJSONPath("next", "ship it")
	post("promote", `{}`).AssertOK().AssertJSONPath("tasks.2.text", "ship it").AssertJSONPath("next", "")
	post("promote", `{}`).AssertBadRequest()
	post("delete", `{"index":2,"text":"ship it"}`).AssertOK()
	post("delete", `{"index":1,"text":"Second task"}`).AssertOK().AssertDontSee("Second task")
	post("delete", `{"index":0}`).AssertBadRequest().AssertExactJSON(map[string]string{"error": "invalid task"})
	post("delete", `{"index":5,"text":"x"}`).AssertNotFound()
	post("delete", `{"index":-1,"text":"x"}`).AssertBadRequest()
	post("rename-all", `{}`).AssertNotFound().AssertExactJSON(map[string]string{"error": "unknown action"})
	tests.Do(client, "POST", "/api/today/add", `{"newText":"x"}`, map[string]string{"Sec-Fetch-Site": "cross-site"}).AssertForbidden()
	tests.Do(client, "POST", "/api/open/today", "", sameOrigin).AssertNotFound()

	client.AssertDatabaseCount("tasks", 1)
	client.AssertDatabaseHas("tasks", db.Values{"text": "First task", "done": true})
}

func TestDoneHistoryListsTheArchiveNewestDayFirst(t *testing.T) {
	client := tests.New(t)
	tests.FakeMac(client)
	history := func() *webtest.Response { return tests.Do(client, "GET", "/api/done", "", nil) }

	history().AssertOK().AssertExactJSON(map[string]any{"days": []any{}})

	for _, row := range []models.DoneTask{{Day: "2026-12-01", Text: "Fix bug"}, {Day: "2026-12-03", Text: "Review PR"}, {Day: "2026-12-01", Text: "Deploy"}} {
		if err := model.Create(client.Context(), &row); err != nil {
			t.Fatal(err)
		}
	}
	history().AssertOK().AssertExactJSON(map[string]any{"days": []any{
		map[string]any{"day": "2026-12-03", "tasks": []any{"Review PR"}},
		map[string]any{"day": "2026-12-01", "tasks": []any{"Fix bug", "Deploy"}},
	}})
	tests.Do(client, "GET", "/api/done", "", map[string]string{"X-Desk-Token": ""}).AssertUnauthorized()
	tests.Do(client, "POST", "/api/open/done", "", sameOrigin).AssertNotFound()
}

func TestTodayRolloverArchivesDoneTasksOnNewDay(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	day := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)
	s := today.New(slog.New(slog.NewTextHandler(io.Discard, nil)), func() time.Time { return day })
	must := func(got today.Today, err error) today.Today {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	must(s.Toggle(ctx, 0, "Prioritas 1"))
	must(s.Toggle(ctx, 2, "Prioritas 3"))
	must(s.SetNext(ctx, "write tests"))
	if got := must(s.Read(ctx)); len(got.Tasks) != 3 {
		t.Fatalf("same day must not archive: %+v", got)
	}
	client.AssertDatabaseEmpty("done_tasks")

	day = day.Add(24 * time.Hour)
	got := must(s.Read(ctx))
	if len(got.Tasks) != 1 || got.Tasks[0].Text != "Prioritas 2" || got.Tasks[0].Done || got.Next != "write tests" {
		t.Fatalf("after rollover = %+v", got)
	}
	client.AssertDatabaseCount("done_tasks", 2)
	client.AssertDatabaseHas("done_tasks", db.Values{"day": "2026-12-01", "text": "Prioritas 3"})

	must(s.Toggle(ctx, 0, "Prioritas 2"))
	must(s.Read(ctx))
	client.AssertDatabaseCount("done_tasks", 2)

	day = day.Add(48 * time.Hour)
	history, err := s.History(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := []today.Day{{Day: "2026-12-02", Tasks: []string{"Prioritas 2"}}, {Day: "2026-12-01", Tasks: []string{"Prioritas 1", "Prioritas 3"}}}; !reflect.DeepEqual(history, want) {
		t.Fatalf("history must roll over first: %+v", history)
	}
	if got := must(s.Read(ctx)); len(got.Tasks) != 0 {
		t.Fatalf("second rollover = %+v", got)
	}
	client.AssertDatabaseHas("done_tasks", db.Values{"day": "2026-12-02", "text": "Prioritas 2"})
}
