package dashboard

import (
	"context"
	"log/slog"
	"time"

	"app/internal/system"
)

type State struct {
	Now       time.Time                `json:"now"`
	Bluetooth system.BluetoothSnapshot `json:"bluetooth"`
	Network   system.NetworkStatus     `json:"network"`
	ADB       system.ADBSnapshot       `json:"adb"`
	Services  []system.ServiceStatus   `json:"services"`
	Warnings  []string                 `json:"warnings,omitempty"`
}

type Service struct {
	Bluetooth interface {
		Snapshot() system.BluetoothSnapshot
	}
	Network interface{ Snapshot() system.NetworkStatus }
	ADB     interface{ Snapshot() system.ADBSnapshot }
	Ports   interface{ Snapshot() []system.ServiceStatus }
	Log     *slog.Logger
	Now     func() time.Time
}

func (s *Service) State(ctx context.Context) State {
	return State{
		Now:       s.Now(),
		Bluetooth: s.Bluetooth.Snapshot(),
		Network:   s.Network.Snapshot(),
		ADB:       s.ADB.Snapshot(),
		Services:  s.Ports.Snapshot(),
	}
}
