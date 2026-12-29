package feature_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"app/internal/claude"
	deskconfig "app/internal/config"
	"app/services"
	"app/tests"
)

func claudeStatus(t *testing.T, client *laraveltest.Client) (claude.Status, []string) {
	t.Helper()
	var st struct {
		Claude   claude.Status `json:"claude"`
		Warnings []string      `json:"warnings"`
	}
	res := tests.Do(client, "GET", "/api/state", "", nil).AssertOK()
	if err := json.Unmarshal([]byte(res.Body), &st); err != nil {
		t.Fatal(err)
	}
	return st.Claude, st.Warnings
}

func ago(d time.Duration) string { return time.Now().Add(-d).UTC().Format(time.RFC3339) }

func writeBoard(t *testing.T, client *laraveltest.Client) {
	t.Helper()
	writeDeskFile(t, client, "claude-board.json", fmt.Sprintf(`{"id":"state","data":{"tasksAt":%q,"threads":[
		{"id":"cmsg_done","title":"Finished","state":"done","where":"web","lastAt":%q,"steps":[{"t":"a","s":"done"}]},
		{"id":"cmsg_old","title":"Finished long ago","state":"done","lastAt":%q},
		{"id":"cmsg_work","title":"Busy","state":"working","lastAt":%q,"steps":[{"t":"a","s":"done"},{"t":"b","s":"doing"},{"t":"c","s":"todo"}]},
		{"id":"cmsg_ask","title":"Question","state":"blocked","lastAt":%q},
		{"id":"../evil","title":"Bad id","state":"blocked","lastAt":%q},
		{"id":"cmsg_new","title":"Unknown state","state":"dreaming","lastAt":%q}]}}`,
		ago(time.Hour), ago(time.Hour), ago(8*24*time.Hour), ago(time.Hour), ago(2*time.Hour), ago(0), ago(0)))
}

func TestClaudeLimitsAndTasks(t *testing.T) {
	client := tests.NewDesk(t, func(c *deskconfig.Config) { c.ClaudeProject = "chan_demo1" })
	mac := tests.FakeMac(client)
	writeBoard(t, client)
	writeDeskFile(t, client, "claude-usage.json", fmt.Sprintf(`{"five":{"percentUsed":38.6,"resetsAt":%q},"week":{"percentUsed":61,"resetsAt":%q}}`,
		ago(time.Minute), ago(-time.Hour)))

	st, warnings := claudeStatus(t, client)
	if len(warnings) != 0 || st.Stale || !st.Linked || st.LimitsAt == nil || st.TasksAt == nil {
		t.Fatalf("status = %+v, warnings = %q", st, warnings)
	}
	if len(st.Limits) != 2 || st.Limits[0].Used != 38 || !st.Limits[0].Expired || st.Limits[1].Used != 61 || st.Limits[1].Expired {
		t.Fatalf("limits = %+v", st.Limits)
	}
	ids := make([]string, len(st.Tasks))
	for i, task := range st.Tasks {
		ids[i] = task.ID
	}
	if want := []string{"cmsg_ask", "cmsg_work", "cmsg_done"}; !slices.Equal(ids, want) {
		t.Fatalf("tasks = %q, want %q", ids, want)
	}
	if !st.Tasks[0].NeedsYou || st.Tasks[1].Step != "b" || st.Tasks[1].StepsDone != 1 || st.Tasks[1].Steps != 3 {
		t.Fatalf("tasks = %+v", st.Tasks)
	}

	tests.Do(client, "POST", "/api/open/thread/cmsg_ask", "", sameOrigin).AssertNoContent()
	tests.Do(client, "POST", "/api/open/thread/cmsg_other", "", sameOrigin).AssertNotFound()
	if got := mac.Opened(); !slices.Equal(got, []string{"https://claude.ai/code/project/chan_demo1?thread=cmsg_ask"}) {
		t.Fatalf("opened = %q", got)
	}
}

func TestClaudeWithoutDataOrProject(t *testing.T) {
	client := tests.New(t)
	mac := tests.FakeMac(client)
	if st, warnings := claudeStatus(t, client); len(warnings) != 0 || st.LimitsAt != nil || st.TasksAt != nil || st.Limits == nil || st.Tasks == nil || st.Stale {
		t.Fatalf("missing files are not an error: %+v, warnings = %q", st, warnings)
	}

	writeBoard(t, client)
	writeDeskFile(t, client, "claude-usage.json", `{"five":`)
	st, warnings := claudeStatus(t, client)
	if !slices.Equal(warnings, []string{"claude"}) || len(st.Limits) != 0 || len(st.Tasks) != 3 || st.Linked {
		t.Fatalf("a broken file only hides its own part: %+v, warnings = %q", st, warnings)
	}
	tests.Do(client, "POST", "/api/open/thread/cmsg_ask", "", sameOrigin).AssertNotFound()
	if got := mac.Opened(); len(got) != 0 {
		t.Fatalf("opened = %q", got)
	}
}

func TestClaudeDataTurnsStale(t *testing.T) {
	client := tests.New(t)
	writeDeskFile(t, client, "claude-usage.json", fmt.Sprintf(`{"week":{"percentUsed":5,"resetsAt":%q}}`, ago(-time.Hour)))
	path := filepath.Join(services.From(client.Context()).Dir, "claude-usage.json")
	old := time.Now().Add(-4 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if st, _ := claudeStatus(t, client); !st.Stale || len(st.Limits) != 1 {
		t.Fatalf("status = %+v", st)
	}
}
