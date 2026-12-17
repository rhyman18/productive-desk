package services

import (
	"context"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	deskconfig "app/internal/config"
	"app/internal/macos"
)

type recorder struct{ calls []string }

func (r *recorder) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	return nil, nil
}

func TestHookQueueRunsInOrderAndDropsWhenFull(t *testing.T) {
	rec := &recorder{}
	cfg := deskconfig.Config{FocusOnShortcut: "On", FocusOffShortcut: "Off"}
	q := newHookQueue(&macos.Mac{Run: rec}, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))

	for range 9 {
		q.FocusStarted(time.Time{})
		q.FocusStopped()
	}
	q.drain(context.Background())

	want := []string{}
	for range 8 {
		want = append(want, "shortcuts run On", "shortcuts run Off")
	}
	if !reflect.DeepEqual(rec.calls, want) {
		t.Fatalf("calls = %q", rec.calls)
	}

	cfg.FocusOnShortcut = ""
	q = newHookQueue(&macos.Mac{Run: rec}, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	q.FocusStarted(time.Time{})
	if len(q.jobs) != 0 {
		t.Fatal("an empty shortcut name must not be queued")
	}
}

func TestHooksDrainOnShutdown(t *testing.T) {
	for _, tick := range Ticks {
		if tick.Name == "hooks" {
			if !tick.RunOnShutdown {
				t.Fatal("the hooks tick must run on shutdown so a queued Focus Off still runs")
			}
			return
		}
	}
	t.Fatal("no hooks tick")
}
