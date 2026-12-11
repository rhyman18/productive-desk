package dashboard

import (
	"context"
	"log/slog"
	"time"

	"app/internal/apps"
	"app/internal/pomodoro"
	"app/internal/projects"
	"app/internal/ssh"
	"app/internal/system"
	"app/internal/today"
)

type State struct {
	Now       time.Time                `json:"now"`
	Pomodoro  pomodoro.View            `json:"pomodoro"`
	Apps      []apps.App               `json:"apps"`
	Folders   []apps.Folder            `json:"folders"`
	Projects  []projects.Project       `json:"projects"`
	Today     *today.Today             `json:"today"`
	Bluetooth system.BluetoothSnapshot `json:"bluetooth"`
	Network   system.NetworkStatus     `json:"network"`
	ADB       system.ADBSnapshot       `json:"adb"`
	Services  []system.ServiceStatus   `json:"services"`
	SSH       []ssh.Host               `json:"ssh"`
	Warnings  []string                 `json:"warnings,omitempty"`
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
	SSH interface {
		List(ctx context.Context) ([]ssh.Host, error)
	}
	Bluetooth interface {
		Snapshot() system.BluetoothSnapshot
	}
	Network interface{ Snapshot() system.NetworkStatus }
	ADB     interface{ Snapshot() system.ADBSnapshot }
	Ports   interface{ Snapshot() []system.ServiceStatus }
	Log     *slog.Logger
	Now     func() time.Time
}

// NOTE: a failing file-backed source degrades to an empty card plus a warning instead of failing
// the whole poll, so one unreadable file never blanks the dashboard.
func (s *Service) State(ctx context.Context) State {
	st := State{
		Now:       s.Now(),
		Pomodoro:  s.Pomodoro.View(ctx),
		Apps:      s.Apps.Apps(ctx),
		Folders:   s.Apps.Folders(),
		Projects:  []projects.Project{},
		Bluetooth: s.Bluetooth.Snapshot(),
		Network:   s.Network.Snapshot(),
		ADB:       s.ADB.Snapshot(),
		Services:  s.Ports.Snapshot(),
		SSH:       []ssh.Host{},
	}
	if hosts, err := s.SSH.List(ctx); err != nil {
		s.Log.Warn("ssh shortcuts unavailable", "err", err)
		st.Warnings = append(st.Warnings, "ssh")
	} else {
		st.SSH = hosts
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
	return st
}
