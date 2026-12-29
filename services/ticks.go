package services

import (
	"context"
	"time"

	laravel "go.laravel.com"
)

// Ticks replace deskd's background goroutines. They run only in the serving process, so
// commands like doctor or migrate never poll the system.
var Ticks = []laravel.Tick{
	poll("pomodoro", time.Second, func(ctx context.Context, s *Services) { s.Pomodoro.Tick(ctx) }),
	drainHooks(),
	poll("bluetooth", 30*time.Second, func(ctx context.Context, s *Services) { s.Bluetooth.Refresh(ctx) }),
	poll("network", 10*time.Second, func(ctx context.Context, s *Services) { s.Network.Refresh(ctx) }),
	poll("ports", 10*time.Second, func(ctx context.Context, s *Services) { s.Ports.Refresh(ctx) }),
	poll("pullrequests", 5*time.Minute, func(ctx context.Context, s *Services) { s.Bitbucket.Refresh(ctx) }),
}

// NOTE: the hooks tick also runs once on shutdown, after requests and the pomodoro tick have
// stopped, so a "Focus Off" queued just before a restart still runs instead of leaving Focus on.
func drainHooks() laravel.Tick {
	t := poll("hooks", time.Second, func(ctx context.Context, s *Services) { s.hooks.drain(ctx) })
	t.RunOnShutdown = true
	return t
}

func poll(name string, every time.Duration, refresh func(context.Context, *Services)) laravel.Tick {
	return laravel.Tick{
		Name:        name,
		Every:       every,
		Immediately: true,
		When:        func(h laravel.Host) bool { return h.IsServer() },
		Run: func(ctx context.Context) error {
			refresh(ctx, From(ctx))
			return nil
		},
	}
}
