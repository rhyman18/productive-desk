package feature_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"go.laravel.com/db"

	"app/internal/calendar"
	"app/services"
	"app/tests"
)

func TestImportLegacyStateFiles(t *testing.T) {
	client := tests.New(t)
	dir := services.From(client.Context()).Dir
	notes := t.TempDir()

	var cfg map[string]any
	data, _ := os.ReadFile(filepath.Join(dir, "config.json"))
	json.Unmarshal(data, &cfg)
	cfg["todayFile"] = filepath.Join(notes, "today.md")
	data, _ = json.Marshal(cfg)

	sources := map[string]string{
		filepath.Join(dir, "config.json"):       string(data),
		filepath.Join(notes, "today.md"):        "# Today\r\n- [x] Fix bug\r\n* [ ] Review PR #142  \r\nnotes here\r\nNext: tulis test\r\n",
		filepath.Join(dir, "today-state.json"):  `{"day":"2026-12-10","archived":"abc"}`,
		filepath.Join(dir, "done.md"):           "# Done\n\n## 2026-12-01\n- [x] Deploy\n- [x] Ship\n\n## 2026-12-02\n- [x] Review\n",
		filepath.Join(dir, "scratchpad.md"):     "  ip 10.0.0.1\n",
		filepath.Join(dir, "ssh.json"):          `[{"id":"abcdefabcdef","name":"old","user":"deploy","host":"10.0.0.5","port":22}]`,
		filepath.Join(dir, "pomodoro.json"):     `{"preset":2,"mode":"short_break","status":"paused","total":600000000000,"remaining":120000000000,"endsAt":"0001-01-01T00:00:00Z","sessions":3,"day":"2026-12-10"}`,
		filepath.Join(dir, "google-token.json"): `{"access_token":"at","refresh_token":"refresh-secret-1","token_type":"Bearer","scope":"` + calendar.Scope + `","expiry":"2026-12-10T10:00:00Z"}`,
	}
	for path, body := range sources {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	res := client.Command("import")
	res.AssertSuccessful()
	res.AssertOutputContains(`2 task(s), next "tulis test", 2 other line(s)`)
	res.AssertOutputContains("3 task(s) across 2 day(s)")
	res.AssertOutputMissing("refresh-secret-1")

	client.AssertDatabaseHas("today_lists", db.Values{"day": "2026-12-10", "next": "tulis test"})
	client.AssertDatabaseHas("tasks", db.Values{"position": 1, "text": "Review PR #142", "done": false})
	client.AssertDatabaseCount("done_tasks", 3)
	client.AssertDatabaseHas("done_tasks", db.Values{"day": "2026-12-02", "text": "Review"})
	client.AssertDatabaseHas("notes", db.Values{"text": "  ip 10.0.0.1\n", "version": 1})
	client.AssertDatabaseHas("ssh_hosts", db.Values{"id": "abcdefabcdef", "user": "deploy"})
	client.AssertDatabaseHas("pomodoro_states", db.Values{"preset": 2, "mode": "short_break", "remaining_ms": 120000, "sessions": 3})
	client.AssertDatabaseHas("google_tokens", db.Values{"refresh_token": "refresh-secret-1", "scope": calendar.Scope})

	tests.Do(client, "GET", "/api/state", "", nil).AssertOK().
		AssertJSONPath("pomodoro.status", "paused").AssertJSONPath("ssh.0.id", "abcdefabcdef").AssertJSONCount("today.tasks", 1)
	client.AssertDatabaseHas("done_tasks", db.Values{"day": "2026-12-10", "text": "Fix bug"})

	client.Command("import").AssertOutputContains("skipped, today_lists already has data")
	client.AssertDatabaseCount("done_tasks", 4)
	client.Command("import --force").AssertSuccessful()
	client.AssertDatabaseCount("done_tasks", 3)
	client.AssertDatabaseCount("tasks", 2)

	for path, body := range sources {
		if got, _ := os.ReadFile(path); string(got) != body {
			t.Fatalf("%s changed", path)
		}
	}
}

func TestImportWithoutLegacyFiles(t *testing.T) {
	client := tests.New(t)
	res := client.Command("import")
	res.AssertSuccessful()
	res.AssertOutputContains("today.md, skipped")
	client.AssertDatabaseEmpty("tasks")
}
