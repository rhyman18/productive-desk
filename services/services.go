package services

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/internal/apps"
	"app/internal/bitbucket"
	"app/internal/calendar"
	"app/internal/claude"
	deskconfig "app/internal/config"
	"app/internal/dashboard"
	"app/internal/execx"
	"app/internal/macos"
	"app/internal/pomodoro"
	"app/internal/projects"
	"app/internal/scratch"
	"app/internal/system"
	"app/internal/today"
)

type Services struct {
	Dir   string
	Cfg   deskconfig.Config
	Token string

	// NOTE: a pointer so tests can swap Mac.Run for a fake after the services are built.
	Mac       *macos.Mac
	Apps      *apps.Service
	Projects  *projects.Service
	Pomodoro  *pomodoro.Service
	Today     *today.Service
	Scratch   *scratch.Service
	Google    *calendar.Google
	Calendar  *calendar.Service
	hooks     *hookQueue
	Bluetooth *system.Bluetooth
	Network   *system.Network
	Ports     *system.Ports
	Bitbucket *bitbucket.Service
	Claude    *claude.Service
	Dashboard *dashboard.Service
}

func New(env *config.Env, app *laravel.App) Services {
	s, err := Load(env)
	if err != nil {
		// NOTE: bootstrap's Register hook already ran Load and aborted startup on this error.
		slog.Error("desk config unavailable", "err", err)
		return s
	}
	log := slog.New(defaultHandler{})
	s.Mac = &macos.Mac{Run: execx.OS{Timeout: 20 * time.Second}}
	s.Apps = apps.New(s.Cfg, s.Mac, log)
	s.hooks = newHookQueue(s.Mac, s.Cfg, log)
	// NOTE: Round(0) drops Go's monotonic reading, which stops while the Mac sleeps; the timer
	// must follow the wall clock like the page and a restored endsAt do.
	s.Pomodoro = pomodoro.New(pomodoro.DBStore{}, s.hooks, log, func() time.Time { return time.Now().Round(0) })
	s.Today = today.New(log, time.Now)
	s.Scratch = scratch.New()
	s.Google = &calendar.Google{SecretPath: filepath.Join(s.Dir, "google-client.json"), Tokens: calendar.DBStore{}}
	s.Calendar = calendar.NewService(s.Google, s.Google, s.Cfg.CalendarID, s.Cfg.HolidayCalendar, 5*time.Minute, time.Now, log)
	s.Projects = projects.New(s.Cfg.ProjectsRoot, s.Cfg.ProjectsLimit, s.Cfg.HiddenProjects, s.Apps)
	run := macRunner{s.Mac}
	s.Bluetooth = system.NewBluetooth(run, filepath.Join(s.Dir, "bt-battery.json"), log)
	s.Network = system.NewNetwork(run, log)
	s.Ports = system.NewPorts(run, s.Cfg.Services, s.Cfg.DockerSocket, log)
	s.Bitbucket = bitbucket.New(filepath.Join(s.Dir, "bitbucket.json"), s.Mac, time.Now, log)
	s.Claude = claude.New(s.Dir, s.Cfg.ClaudeProject, s.Mac, time.Now, log)
	s.Dashboard = &dashboard.Service{
		Pomodoro:  s.Pomodoro,
		Apps:      s.Apps,
		Projects:  s.Projects,
		Today:     s.Today,
		Bluetooth: s.Bluetooth,
		Network:   s.Network,
		Ports:     s.Ports,
		Bitbucket: s.Bitbucket,
		Claude:    s.Claude,
		Log:       log,
		Now:       time.Now,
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

// NOTE: reads Mac.Run on every call, so a runner swapped in after the services are built (the
// tests' fake) also reaches the services that were given a runner rather than the Mac.
type macRunner struct{ mac *macos.Mac }

func (r macRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return r.mac.Run.Run(ctx, name, args...)
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
