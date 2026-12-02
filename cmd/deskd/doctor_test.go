package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"

	"desk/internal/config"
	"desk/internal/macos"
)

type shortcutsDown struct{}

func (shortcutsDown) Run(_ context.Context, name string, _ ...string) ([]byte, error) {
	if name == "shortcuts" {
		return nil, errors.New("shortcuts: command not found")
	}
	return nil, nil
}

func closedPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return port
}

func TestDoctorShortcutsListFailure(t *testing.T) {
	cfg := config.Default()
	cfg.Port = closedPort(t)
	e := env{dir: t.TempDir(), cfg: cfg, log: slog.New(slog.NewTextHandler(io.Discard, nil)), mac: macos.Mac{Run: shortcutsDown{}}}

	var out bytes.Buffer
	if err := runDoctor(context.Background(), &out, e); err != nil {
		t.Fatal(err)
	}
	report := out.String()
	if n := strings.Count(report, "MISSING  shortcuts"); n != 1 {
		t.Fatalf("want one shortcuts failure line, got %d:\n%s", n, report)
	}
	if strings.Contains(report, "create it in the Shortcuts app") {
		t.Fatalf("doctor blames missing shortcuts when listing them failed:\n%s", report)
	}
}
