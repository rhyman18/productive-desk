package feature_test

import (
	"io"
	"log/slog"
	"reflect"
	"strconv"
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

func TestDoneHistoryPagesSearchesAndFilters(t *testing.T) {
	client := tests.New(t)
	tests.FakeMac(client)
	history := func(query string) *webtest.Response { return tests.Do(client, "GET", "/api/done"+query, "", nil) }

	history("").AssertOK().AssertExactJSON(map[string]any{"days": []any{}, "page": 1, "pages": 1, "taskCount": 0, "dayCount": 0})

	seed := []models.DoneTask{
		{Day: "2026-12-01", Text: "Fix bug"}, {Day: "2026-12-05", Text: "Ship 100% done"}, {Day: "2026-12-01", Text: "Deploy"},
		{Day: "2026-12-02", Text: "fix login"}, {Day: "2026-12-03", Text: "Review PR"}, {Day: "2026-12-04", Text: "Meet team"},
		{Day: "2026-12-05", Text: "Write notes"},
	}
	ids := map[string]int64{}
	for _, row := range seed {
		if err := model.Create(client.Context(), &row); err != nil {
			t.Fatal(err)
		}
		ids[row.Text] = row.ID
	}
	task := func(text string) map[string]any { return map[string]any{"id": ids[text], "text": text} }
	day := func(d string, tasks ...map[string]any) map[string]any {
		list := make([]any, len(tasks))
		for i, t := range tasks {
			list[i] = t
		}
		return map[string]any{"day": d, "tasks": list}
	}

	first := map[string]any{"days": []any{
		day("2026-12-05", task("Ship 100% done"), task("Write notes")), day("2026-12-04", task("Meet team")), day("2026-12-03", task("Review PR")),
	}, "page": 1, "pages": 2, "taskCount": 7, "dayCount": 5}
	history("").AssertOK().AssertExactJSON(first)
	last := map[string]any{"days": []any{
		day("2026-12-02", task("fix login")), day("2026-12-01", task("Fix bug"), task("Deploy")),
	}, "page": 2, "pages": 2, "taskCount": 7, "dayCount": 5}
	history("?page=2").AssertOK().AssertExactJSON(last)
	history("?page=9").AssertOK().AssertExactJSON(last)

	history("?q=%20%20FIX%20").AssertOK().AssertExactJSON(map[string]any{"days": []any{
		day("2026-12-02", task("fix login")), day("2026-12-01", task("Fix bug")),
	}, "page": 1, "pages": 1, "taskCount": 2, "dayCount": 2})
	history("?q=%25").AssertOK().AssertJSONPath("taskCount", 1).AssertJSONPath("days.0.tasks.0.text", "Ship 100% done")
	history("?q=_").AssertOK().AssertJSONPath("taskCount", 0)
	history("?from=2026-12-01&to=2026-12-01").AssertOK().AssertJSONPath("taskCount", 2).AssertJSONCount("days", 1)
	history("?from=2026-12-02&to=2026-12-04").AssertOK().AssertJSONPath("taskCount", 3).AssertJSONPath("dayCount", 3).
		AssertJSONPath("days.0.day", "2026-12-04").AssertJSONPath("days.2.day", "2026-12-02")
	history("?from=2026-12-04").AssertOK().AssertJSONPath("taskCount", 3).AssertJSONPath("dayCount", 2)
	history("?to=2026-12-02").AssertOK().AssertJSONPath("taskCount", 3).AssertJSONPath("days.0.day", "2026-12-02")
	history("?from=2026-12-01&to=2026-12-03&q=fix").AssertOK().AssertJSONPath("taskCount", 2)
	history("?from=2026-12-01&to=2026-12-01&q=deploy").AssertOK().AssertJSONPath("taskCount", 1).AssertJSONPath("days.0.tasks.0.text", "Deploy")

	history("?from=2026-13-01").AssertBadRequest().AssertExactJSON(map[string]string{"error": "dates must look like 2026-12-01"})
	history("?to=1%20Dec").AssertBadRequest()
	history("?from=2026-12-04&to=2026-12-02").AssertBadRequest().AssertExactJSON(map[string]string{"error": "from must not be after to"})
	history("?page=0").AssertBadRequest()
	history("?page=x").AssertBadRequest()
	history("?q=" + strings.Repeat("a", 201)).AssertBadRequest()
	tests.Do(client, "GET", "/api/done", "", map[string]string{"X-Desk-Token": ""}).AssertUnauthorized()
	tests.Do(client, "POST", "/api/open/done", "", sameOrigin).AssertNotFound()
}

func TestDoneTasksCanBeEditedAndDeleted(t *testing.T) {
	client := tests.New(t)
	tests.FakeMac(client)
	row := models.DoneTask{Day: "2026-12-01", Text: "Fix bug"}
	if err := model.Create(client.Context(), &row); err != nil {
		t.Fatal(err)
	}
	path := "/api/done/" + strconv.FormatInt(row.ID, 10)

	tests.Do(client, "PUT", path, `{"text":"  Fix   login bug "}`, sameOrigin).AssertNoContent()
	client.AssertDatabaseHas("done_tasks", db.Values{"id": row.ID, "day": "2026-12-01", "text": "Fix login bug"})
	tests.Do(client, "PUT", path, `{"text":"   "}`, sameOrigin).AssertBadRequest()
	tests.Do(client, "PUT", path, `{"text":"`+strings.Repeat("é", 201)+`"}`, sameOrigin).AssertBadRequest()
	tests.Do(client, "PUT", path, `{"text":"x","done":false}`, sameOrigin).AssertBadRequest()
	tests.Do(client, "PUT", "/api/done/999", `{"text":"x"}`, sameOrigin).AssertNotFound()
	tests.Do(client, "PUT", "/api/done/abc", `{"text":"x"}`, sameOrigin).AssertBadRequest().AssertExactJSON(map[string]string{"error": "invalid task id"})
	tests.Do(client, "PUT", path, `{"text":"x"}`, map[string]string{"Sec-Fetch-Site": "cross-site"}).AssertForbidden()
	client.AssertDatabaseHas("done_tasks", db.Values{"id": row.ID, "text": "Fix login bug"})

	tests.Do(client, "DELETE", path, "", map[string]string{"Sec-Fetch-Site": "cross-site"}).AssertForbidden()
	tests.Do(client, "DELETE", path, "", sameOrigin).AssertNoContent()
	client.AssertDatabaseEmpty("done_tasks")
	tests.Do(client, "DELETE", path, "", sameOrigin).AssertNotFound()
	tests.Do(client, "DELETE", "/api/done/0", "", sameOrigin).AssertBadRequest()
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
	history, err := s.History(ctx, today.HistoryQuery{Page: 1})
	if err != nil {
		t.Fatal(err)
	}
	var archived []string
	for _, d := range history.Days {
		for _, task := range d.Tasks {
			archived = append(archived, d.Day+" "+task.Text)
		}
	}
	if want := []string{"2026-12-02 Prioritas 2", "2026-12-01 Prioritas 1", "2026-12-01 Prioritas 3"}; !reflect.DeepEqual(archived, want) {
		t.Fatalf("history must roll over first: %+v", history)
	}
	if got := must(s.Read(ctx)); len(got.Tasks) != 0 {
		t.Fatalf("second rollover = %+v", got)
	}
	client.AssertDatabaseHas("done_tasks", db.Values{"day": "2026-12-02", "text": "Prioritas 2"})
}
