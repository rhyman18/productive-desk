package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"desk/internal/apps"
	"desk/internal/calendar"
	"desk/internal/config"
	"desk/internal/dashboard"
	"desk/internal/execx"
	"desk/internal/macos"
	"desk/internal/pomodoro"
	"desk/internal/projects"
	"desk/internal/scratch"
	"desk/internal/server"
	"desk/internal/ssh"
	"desk/internal/system"
	"desk/internal/today"
	"desk/web"
)

const usage = `deskd — desktop dashboard daemon for Plash

Usage:
  deskd          run the server (default)
  deskd auth     connect Google Calendar (opens the browser)
  deskd doctor   check apps, folders, network, Google and Shortcuts setup
`

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve()
	case "auth":
		err = auth()
	case "doctor":
		err = doctor()
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "deskd:", err)
		os.Exit(1)
	}
}

type env struct {
	dir string
	cfg config.Config
	log *slog.Logger
	mac macos.Mac
}

func setup() (env, error) {
	level := slog.LevelInfo
	if strings.EqualFold(os.Getenv("DESK_LOG_LEVEL"), "debug") {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

	dir, err := config.Dir()
	if err != nil {
		return env{}, err
	}
	cfg, created, err := config.Load(dir)
	if err != nil {
		return env{}, err
	}
	if created {
		log.Info("created default config", "path", filepath.Join(dir, "config.json"))
	}
	return env{dir: dir, cfg: cfg, log: log, mac: macos.Mac{Run: execx.OS{Timeout: 20 * time.Second}}}, nil
}

func (e env) google() *calendar.Google {
	return &calendar.Google{
		SecretPath: filepath.Join(e.dir, "google-client.json"),
		Tokens:     calendar.TokenFile{Path: filepath.Join(e.dir, "google-token.json")},
	}
}

func (e env) batteryFile() string {
	return filepath.Join(e.dir, "bt-battery.json")
}

func serve() error {
	e, err := setup()
	if err != nil {
		return err
	}
	token, err := config.Token(e.dir)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	hooks := newHookWorker(ctx, e.mac, e.cfg, e.log)
	google := e.google()
	pomo := pomodoro.New(pomodoro.FileStore{Path: filepath.Join(e.dir, "pomodoro.json")}, hooks, e.log, time.Now)
	appsSvc := apps.New(e.cfg, e.mac, e.log)
	projectsSvc := projects.New(e.cfg.ProjectsRoot, e.cfg.ProjectsLimit, e.cfg.HiddenProjects, appsSvc)
	todaySvc := today.New(e.cfg.TodayFile, e.cfg.DoneFile, filepath.Join(e.dir, "today-state.json"), appsSvc, e.log)
	sshSvc := ssh.New(ssh.FileStore{Path: filepath.Join(e.dir, "ssh.json")}, e.mac, e.log)
	bt := system.NewBluetooth(e.mac.Run, e.batteryFile(), e.log)
	network := system.NewNetwork(e.mac.Run, e.log)
	adb := system.NewADB(e.mac.Run, e.cfg.AdbPath, e.cfg.ScrcpyPath, e.cfg.ApkInstallScript, e.log)
	ports := system.NewPorts(e.mac.Run, e.cfg.Services, e.cfg.DockerSocket, e.log)

	handler, err := server.New(server.Deps{
		Dashboard: &dashboard.Service{
			Pomodoro:  pomo,
			Apps:      appsSvc,
			Projects:  projectsSvc,
			Today:     todaySvc,
			Bluetooth: bt,
			Network:   network,
			ADB:       adb,
			Ports:     ports,
			SSH:       sshSvc,
			Log:       e.log,
			Now:       time.Now,
		},
		Pomodoro: pomo,
		Apps:     appsSvc,
		Projects: projectsSvc,
		Today:    todaySvc,
		Calendar: calendar.NewService(google, google, e.cfg.CalendarID, e.cfg.HolidayCalendar, 5*time.Minute, time.Now, e.log),
		ADB:      adb,
		Scratch:  scratch.New(e.cfg.ScratchFile, e.log),
		SSH:      sshSvc,
		Web:      web.FS,
		Token:    token,
		Port:     e.cfg.Port,
		Log:      e.log,
		Now:      time.Now,
	})
	if err != nil {
		return err
	}

	go pomo.Run(ctx)
	go bt.Run(ctx, 30*time.Second)
	go network.Run(ctx, 10*time.Second)
	go adb.Run(ctx, 10*time.Second)
	go ports.Run(ctx, 10*time.Second)

	srv := &http.Server{
		Addr:              fmt.Sprintf("127.0.0.1:%d", e.cfg.Port),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      40 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			e.log.Error("shutdown failed", "err", err)
		}
	}()

	e.log.Info("deskd listening", "url", fmt.Sprintf("http://127.0.0.1:%d/", e.cfg.Port), "config", e.dir)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("listen: %w", err)
	}
	e.log.Info("deskd stopped")
	return nil
}

func auth() error {
	e, err := setup()
	if err != nil {
		return err
	}
	g := e.google()
	secret, err := calendar.LoadClientSecret(g.SecretPath)
	if errors.Is(err, calendar.ErrNotConfigured) {
		return fmt.Errorf("put your Google OAuth client (Desktop app) JSON at %s first — see README", g.SecretPath)
	}
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	open := func(u string) error { return e.mac.Open(ctx, u) }
	if err := calendar.Authorize(ctx, secret, g.Tokens, open, os.Stdout); err != nil {
		return err
	}

	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	events, err := g.Events(ctx, e.cfg.CalendarID, start, start.AddDate(0, 0, 1))
	if err != nil {
		return fmt.Errorf("connected, but fetching today's events failed: %w", err)
	}
	fmt.Printf("Connected. %d event(s) today. deskd picks this up automatically, no restart needed.\n", len(events))
	return nil
}
