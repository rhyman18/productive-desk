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
	poll("hooks", time.Second, func(ctx context.Context, s *Services) { s.hooks.drain(ctx) }),
	poll("bluetooth", 30*time.Second, func(ctx context.Context, s *Services) { s.Bluetooth.Refresh(ctx) }),
	poll("network", 10*time.Second, func(ctx context.Context, s *Services) { s.Network.Refresh(ctx) }),
	poll("adb", 10*time.Second, func(ctx context.Context, s *Services) { s.ADB.Refresh(ctx) }),
	poll("ports", 10*time.Second, func(ctx context.Context, s *Services) { s.Ports.Refresh(ctx) }),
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
