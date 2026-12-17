package feature_test

import (
	"encoding/json"
	"testing"
	"time"

	"go.laravel.com/model"

	"app/internal/pomodoro"
	"app/models"
	"app/tests"
)

func TestPomodoroActions(t *testing.T) {
	client := tests.New(t)
	mac := tests.FakeMac(client)

	res := tests.Do(client, "POST", "/api/pomodoro/toggle", "", sameOrigin).AssertOK()
	var v pomodoro.View
	if err := json.Unmarshal([]byte(res.Body), &v); err != nil || v.Status != pomodoro.Running || v.Mode != pomodoro.Focus {
		t.Fatalf("toggle = %s", res.Body)
	}
	tests.Do(client, "POST", "/api/pomodoro/extend", `{"minutes":5}`, sameOrigin).AssertOK().AssertJSONPath("totalMs", float64(55*60*1000))
	tests.Do(client, "POST", "/api/pomodoro/extend", `{"minutes":31}`, sameOrigin).AssertBadRequest().AssertExactJSON(map[string]string{"error": "invalid request"})
	tests.Do(client, "POST", "/api/pomodoro/preset", `{"preset":9}`, sameOrigin).AssertBadRequest()
	tests.Do(client, "POST", "/api/pomodoro/preset", `{"preset":0,"x":1}`, sameOrigin).AssertBadRequest().AssertExactJSON(map[string]string{"error": "invalid JSON body"})
	tests.Do(client, "POST", "/api/pomodoro/explode", "", sameOrigin).AssertNotFound().AssertExactJSON(map[string]string{"error": "unknown action"})
	tests.Do(client, "POST", "/api/pomodoro/toggle", "", map[string]string{"Origin": "http://evil.test"}).AssertForbidden()

	row, err := model.Find[models.PomodoroState](client.Context(), 1)
	if err != nil || row.Status != "running" || row.TotalMs != 55*60*1000 || row.EndsAt == nil {
		t.Fatalf("saved row = %+v, %v", row, err)
	}
	tests.Do(client, "GET", "/api/state", "", nil).AssertOK().AssertJSONPath("pomodoro.status", "running")

	if got := mac.Calls("shortcuts"); len(got) != 0 {
		t.Fatalf("hooks must wait for the hooks tick, ran %q", got)
	}
	client.Tick("hooks")
	if got := mac.Calls("shortcuts"); len(got) != 1 || got[0] != "run Desk Focus On" {
		t.Fatalf("shortcuts = %q", got)
	}
}

func TestPomodoroRestoresSavedState(t *testing.T) {
	client := tests.New(t)
	tests.FakeMac(client)
	tests.Do(client, "POST", "/api/pomodoro/preset", `{"preset":2}`, sameOrigin).AssertOK()

	s := pomodoro.New(pomodoro.DBStore{}, nil, nil, time.Now)
	if v := s.View(client.Context()); v.Preset != 2 || v.Status != pomodoro.Idle || v.TotalMs != 90*60*1000 {
		t.Fatalf("restored = %+v", v)
	}
}
