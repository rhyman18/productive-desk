package dashboard

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"app/internal/apps"
	"app/internal/system"
)

type broken struct{}

func (broken) Apps(context.Context) []apps.App  { return []apps.App{} }
func (broken) Folders() []apps.Folder           { return []apps.Folder{} }
func (broken) Snapshot() []system.ServiceStatus { return []system.ServiceStatus{} }

func newService(log *slog.Logger, b broken) *Service {
	return &Service{
		Apps:      b,
		Ports:     b,
		Bluetooth: system.NewBluetooth(nil, "", log),
		Network:   system.NewNetwork(nil, log),
		ADB:       system.NewADB(nil, "", "", "", log),
		Log:       log,
		Now:       func() time.Time { return time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC) },
	}
}

func TestStateKeys(t *testing.T) {
	st := newService(slog.New(slog.NewTextHandler(io.Discard, nil)), broken{}).State(context.Background())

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
	want := []string{"adb", "apps", "bluetooth", "folders", "network", "now", "services"}
	if !slices.Equal(keys, want) {
		t.Fatalf("keys = %q, want %q", keys, want)
	}
}
