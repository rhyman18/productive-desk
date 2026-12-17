package services

import (
	"context"
	"log/slog"
	"time"

	deskconfig "app/internal/config"
	"app/internal/macos"
)

// hookQueue implements pomodoro.Hooks.
//
// NOTE: jobs are drained one at a time by the "hooks" tick so the "Focus On" and "Focus Off"
// shortcuts never race each other, and a slow shortcut never blocks a request.
type hookQueue struct {
	jobs chan func(context.Context)
	mac  *macos.Mac
	cfg  deskconfig.Config
	log  *slog.Logger
}

func newHookQueue(mac *macos.Mac, cfg deskconfig.Config, log *slog.Logger) *hookQueue {
	return &hookQueue{jobs: make(chan func(context.Context), 16), mac: mac, cfg: cfg, log: log}
}

func (q *hookQueue) enqueue(job func(context.Context)) {
	select {
	case q.jobs <- job:
	default:
		q.log.Warn("hook queue full, dropping job")
	}
}

func (q *hookQueue) drain(ctx context.Context) {
	for {
		select {
		case job := <-q.jobs:
			jobCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			job(jobCtx)
			cancel()
		default:
			return
		}
	}
}

func (q *hookQueue) shortcut(name string) {
	if name == "" {
		return
	}
	q.enqueue(func(ctx context.Context) {
		if err := q.mac.RunShortcut(ctx, name); err != nil {
			q.log.Warn("run shortcut failed", "shortcut", name, "err", err)
		}
	})
}

func (q *hookQueue) FocusStarted(until time.Time) { q.shortcut(q.cfg.FocusOnShortcut) }

func (q *hookQueue) FocusStopped() { q.shortcut(q.cfg.FocusOffShortcut) }

func (q *hookQueue) Notify(title, message string) {
	q.enqueue(func(ctx context.Context) {
		if err := q.mac.Notify(ctx, title, message); err != nil {
			q.log.Warn("notification failed", "err", err)
		}
	})
}
