package apps

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"

	"desk/internal/config"
)

var ErrNotFound = errors.New("not found")

type Launcher interface {
	Open(ctx context.Context, args ...string) error
	Processes(ctx context.Context) ([]string, error)
}

type App struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Icon        string `json:"icon"`
	Group       string `json:"group"`
	Installed   bool   `json:"installed"`
	Running     bool   `json:"running"`
	MuteInFocus bool   `json:"muteInFocus"`
}

type Folder struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Icon   string `json:"icon"`
	Exists bool   `json:"exists"`
}

type Service struct {
	apps     []config.App
	folders  []config.Folder
	editor   string
	launcher Launcher
	log      *slog.Logger
}

func New(cfg config.Config, l Launcher, log *slog.Logger) *Service {
	return &Service{apps: cfg.Apps, folders: cfg.Folders, editor: cfg.EditorApp, launcher: l, log: log}
}

func (s *Service) Apps(ctx context.Context) []App {
	procs, err := s.launcher.Processes(ctx)
	if err != nil {
		s.log.Warn("list processes failed", "err", err)
	}
	res := make([]App, 0, len(s.apps))
	for _, a := range s.apps {
		res = append(res, App{
			ID:          a.ID,
			Name:        a.Name,
			Icon:        a.Icon,
			Group:       a.Group,
			Installed:   exists(a.Path),
			Running:     isRunning(procs, a.Path),
			MuteInFocus: a.MuteInFocus,
		})
	}
	return res
}

func (s *Service) Folders() []Folder {
	res := make([]Folder, 0, len(s.folders))
	for _, f := range s.folders {
		res = append(res, Folder{ID: f.ID, Name: f.Name, Icon: f.Icon, Exists: exists(f.Path)})
	}
	return res
}

func (s *Service) OpenApp(ctx context.Context, id string) error {
	for _, a := range s.apps {
		if a.ID == id {
			s.log.Info("open app", "app", id)
			return s.launcher.Open(ctx, "-a", a.Path)
		}
	}
	return ErrNotFound
}

func (s *Service) OpenFolder(ctx context.Context, id string) error {
	for _, f := range s.folders {
		if f.ID == id {
			s.log.Info("open folder", "folder", id)
			return s.launcher.Open(ctx, f.Path)
		}
	}
	return ErrNotFound
}

func (s *Service) OpenInEditor(ctx context.Context, path string) error {
	s.log.Info("open in editor", "path", path)
	return s.launcher.Open(ctx, "-a", s.editor, path)
}

func isRunning(procs []string, appPath string) bool {
	prefix := strings.TrimSuffix(appPath, "/") + "/Contents/"
	for _, p := range procs {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
