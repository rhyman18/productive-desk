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
	"app/internal/calendar"
	deskconfig "app/internal/config"
	"app/internal/dashboard"
	"app/internal/execx"
	"app/internal/macos"
	"app/internal/pomodoro"
	"app/internal/projects"
	"app/internal/scratch"
	"app/internal/ssh"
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
	SSH       *ssh.Service
	Google    *calendar.Google
	Calendar  *calendar.Service
	hooks     *hookQueue
	Bluetooth *system.Bluetooth
	Network   *system.Network
	ADB       *system.ADB
	Ports     *system.Ports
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
	s.Today = today.New(filepath.Join(s.Dir, "done-history.md"), s.Apps, log, time.Now)
	s.Scratch = scratch.New()
	s.SSH = ssh.New(ssh.DBStore{}, s.Mac, log)
	s.Google = &calendar.Google{SecretPath: filepath.Join(s.Dir, "google-client.json"), Tokens: calendar.DBStore{}}
	s.Calendar = calendar.NewService(s.Google, s.Google, s.Cfg.CalendarID, s.Cfg.HolidayCalendar, 5*time.Minute, time.Now, log)
	s.Projects = projects.New(s.Cfg.ProjectsRoot, s.Cfg.ProjectsLimit, s.Cfg.HiddenProjects, s.Apps)
	s.Bluetooth = system.NewBluetooth(s.Mac.Run, filepath.Join(s.Dir, "bt-battery.json"), log)
	s.Network = system.NewNetwork(s.Mac.Run, log)
	s.ADB = system.NewADB(s.Mac.Run, s.Cfg.AdbPath, s.Cfg.ScrcpyPath, s.Cfg.ApkInstallScript, log)
	s.Ports = system.NewPorts(s.Mac.Run, s.Cfg.Services, s.Cfg.DockerSocket, log)
	s.Dashboard = &dashboard.Service{
		Pomodoro:  s.Pomodoro,
		Apps:      s.Apps,
		Projects:  s.Projects,
		Today:     s.Today,
		SSH:       s.SSH,
		Bluetooth: s.Bluetooth,
		Network:   s.Network,
		ADB:       s.ADB,
		Ports:     s.Ports,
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

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
