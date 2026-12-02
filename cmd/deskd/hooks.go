package main

import (
	"context"
	"log/slog"
	"time"

	"desk/internal/config"
	"desk/internal/macos"
)

type hookWorker struct {
	jobs chan func(context.Context)
	mac  macos.Mac
	cfg  config.Config
	log  *slog.Logger
}

// NOTE: hooks run on one goroutine so "Focus On" and "Focus Off" shortcuts never race each other.
func newHookWorker(ctx context.Context, mac macos.Mac, cfg config.Config, log *slog.Logger) *hookWorker {
	w := &hookWorker{jobs: make(chan func(context.Context), 16), mac: mac, cfg: cfg, log: log}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case job := <-w.jobs:
				jobCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
				job(jobCtx)
				cancel()
			}
		}
	}()
	return w
}

func (w *hookWorker) enqueue(job func(context.Context)) {
	select {
	case w.jobs <- job:
	default:
		w.log.Warn("hook queue full, dropping job")
	}
}

func (w *hookWorker) shortcut(name string) {
	if name == "" {
		return
	}
	w.enqueue(func(ctx context.Context) {
		if err := w.mac.RunShortcut(ctx, name); err != nil {
			w.log.Warn("run shortcut failed", "shortcut", name, "err", err)
		}
	})
}

func (w *hookWorker) FocusStarted(until time.Time) { w.shortcut(w.cfg.FocusOnShortcut) }

func (w *hookWorker) FocusStopped() { w.shortcut(w.cfg.FocusOffShortcut) }

func (w *hookWorker) Notify(title, message string) {
	w.enqueue(func(ctx context.Context) {
		if err := w.mac.Notify(ctx, title, message); err != nil {
			w.log.Warn("notification failed", "err", err)
		}
	})
}
