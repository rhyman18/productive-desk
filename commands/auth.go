package commands

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.laravel.com/console"

	"app/internal/calendar"
	"app/services"
)

// Auth connects deskd to Google Calendar with the OAuth client in DESK_HOME/google-client.json.
type Auth struct{}

func (*Auth) Name() string        { return "auth" }
func (*Auth) Description() string { return "Connect deskd to Google Calendar" }

func (*Auth) Run(ctx context.Context, c *console.Console) error {
	s := services.From(ctx)
	secret, err := calendar.LoadClientSecret(s.Google.SecretPath)
	if errors.Is(err, calendar.ErrNotConfigured) {
		return fmt.Errorf("put your Google OAuth client (Desktop app) JSON at %s first, see README", s.Google.SecretPath)
	}
	if err != nil {
		return err
	}

	open := func(u string) error { return s.Mac.Open(ctx, u) }
	if err := calendar.Authorize(ctx, secret, s.Google.Tokens, open, c.Stdout()); err != nil {
		return err
	}

	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	events, err := s.Google.Events(ctx, s.Cfg.CalendarID, start, start.AddDate(0, 0, 1))
	if err != nil {
		return fmt.Errorf("connected, but fetching today's events failed: %w", err)
	}
	c.Successf("Connected. %d event(s) today. deskd picks this up automatically, no restart needed.", len(events))
	return nil
}
