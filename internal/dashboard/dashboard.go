package dashboard

import (
	"context"
	"log/slog"
	"time"

	"app/internal/apps"
	"app/internal/bitbucket"
	"app/internal/claude"
	"app/internal/pomodoro"
	"app/internal/projects"
	"app/internal/system"
	"app/internal/today"
)

type State struct {
	Now          time.Time                `json:"now"`
	Pomodoro     pomodoro.View            `json:"pomodoro"`
	Apps         []apps.App               `json:"apps"`
	Folders      []apps.Folder            `json:"folders"`
	Projects     []projects.Project       `json:"projects"`
	Today        *today.Today             `json:"today"`
	Bluetooth    system.BluetoothSnapshot `json:"bluetooth"`
	Network      system.NetworkStatus     `json:"network"`
	Services     []system.ServiceStatus   `json:"services"`
	PullRequests bitbucket.Snapshot       `json:"pullRequests"`
	Claude       claude.Status            `json:"claude"`
	Warnings     []string                 `json:"warnings,omitempty"`
}

type Service struct {
	Pomodoro interface {
		View(ctx context.Context) pomodoro.View
	}
	Apps interface {
		Apps(ctx context.Context) []apps.App
		Folders() []apps.Folder
	}
	Projects interface {
		Recent() ([]projects.Project, error)
	}
	Today interface {
		Read(ctx context.Context) (today.Today, error)
	}
	Bluetooth interface {
		Snapshot() system.BluetoothSnapshot
	}
	Network   interface{ Snapshot() system.NetworkStatus }
	Ports     interface{ Snapshot() []system.ServiceStatus }
	Bitbucket interface{ Snapshot() bitbucket.Snapshot }
	Claude    interface{ Read() (claude.Status, error) }
	Log       *slog.Logger
	Now       func() time.Time
}

// NOTE: a failing file-backed source degrades to an empty card plus a warning instead of failing
// the whole poll, so one unreadable file never blanks the dashboard.
func (s *Service) State(ctx context.Context) State {
	st := State{
		Now:          s.Now(),
		Pomodoro:     s.Pomodoro.View(ctx),
		Apps:         s.Apps.Apps(ctx),
		Folders:      s.Apps.Folders(),
		Projects:     []projects.Project{},
		Bluetooth:    s.Bluetooth.Snapshot(),
		Network:      s.Network.Snapshot(),
		Services:     s.Ports.Snapshot(),
		PullRequests: s.Bitbucket.Snapshot(),
	}
	if p, err := s.Projects.Recent(); err != nil {
		s.Log.Warn("projects unavailable", "err", err)
		st.Warnings = append(st.Warnings, "projects")
	} else {
		st.Projects = p
	}
	if t, err := s.Today.Read(ctx); err != nil {
		s.Log.Warn("today unavailable", "err", err)
		st.Warnings = append(st.Warnings, "today")
	} else {
		st.Today = &t
	}
	c, err := s.Claude.Read()
	if err != nil {
		s.Log.Warn("claude data unavailable", "err", err)
		st.Warnings = append(st.Warnings, "claude")
	}
	st.Claude = c
	return st
}
