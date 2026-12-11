package services

import (
	"context"
	"fmt"
	"log/slog"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	deskconfig "app/internal/config"
)

type Services struct {
	Dir   string
	Cfg   deskconfig.Config
	Token string
}

func New(env *config.Env, app *laravel.App) Services {
	s, err := Load(env)
	if err != nil {
		// NOTE: bootstrap's Register hook already ran Load and aborted startup on this error.
		slog.Error("desk config unavailable", "err", err)
	}
	return s
}

// Load reads the desk config dir (DESK_HOME, default ~/.config/desk), its config.json and API token.
func Load(env *config.Env) (Services, error) {
	dir := env.String("DESK_HOME", "")
	if dir == "" {
		d, err := deskconfig.Dir()
		if err != nil {
			return Services{}, err
		}
		dir = d
	}
	cfg, created, err := deskconfig.Load(dir)
	if err != nil {
		return Services{}, err
	}
	if created {
		slog.Info("created default config", "path", dir+"/config.json")
	}
	token, err := deskconfig.Token(dir)
	if err != nil {
		return Services{}, fmt.Errorf("api token: %w", err)
	}
	return Services{Dir: dir, Cfg: cfg, Token: token}, nil
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
