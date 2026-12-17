package dashboard

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"slices"
	"testing"
	"time"

	"app/internal/apps"
	"app/internal/pomodoro"
	"app/internal/projects"
	"app/internal/ssh"
	"app/internal/system"
	"app/internal/today"
)

type broken struct{}

var errDown = errors.New("disk unavailable")

func (broken) Apps(context.Context) []apps.App           { return []apps.App{} }
func (broken) Folders() []apps.Folder                    { return []apps.Folder{} }
func (broken) View(context.Context) pomodoro.View        { return pomodoro.View{} }
func (broken) Read(context.Context) (today.Today, error) { return today.Today{}, errDown }
func (broken) List(context.Context) ([]ssh.Host, error)  { return nil, errDown }
func (broken) Recent() ([]projects.Project, error)       { return nil, errDown }
func (broken) Snapshot() []system.ServiceStatus          { return []system.ServiceStatus{} }

func newService(log *slog.Logger, b broken) *Service {
	return &Service{
		Pomodoro:  b,
		Apps:      b,
		Projects:  b,
		Today:     b,
		SSH:       b,
		Ports:     b,
		Bluetooth: system.NewBluetooth(nil, "", log),
		Network:   system.NewNetwork(nil, log),
		ADB:       system.NewADB(nil, "", "", "", log),
		Log:       log,
		Now:       func() time.Time { return time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC) },
	}
}

func TestStateDegradesFailingSourcesToWarnings(t *testing.T) {
	st := newService(slog.New(slog.NewTextHandler(io.Discard, nil)), broken{}).State(context.Background())
	if !reflect.DeepEqual(st.Warnings, []string{"ssh", "projects", "today"}) {
		t.Fatalf("warnings = %q", st.Warnings)
	}

	raw, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(body))
	for k := range body {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	// NOTE: the page reads these exact keys; changing the set breaks public/assets/app.js.
	want := []string{"adb", "apps", "bluetooth", "folders", "network", "now", "pomodoro", "projects", "services", "ssh", "today", "warnings"}
	if !slices.Equal(keys, want) {
		t.Fatalf("keys = %q, want %q", keys, want)
	}
	if string(body["projects"]) != "[]" || string(body["ssh"]) != "[]" || string(body["today"]) != "null" {
		t.Fatalf("fallback: projects=%s", body["projects"])
	}
}
