package scratch

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWriteReadAndConflict(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes", "scratchpad.md")
	s := New(path, slog.New(slog.NewTextHandler(io.Discard, nil)))

	empty, err := s.Read()
	if err != nil || empty.Text != "" || empty.Version != "" {
		t.Fatalf("missing file = %+v, %v", empty, err)
	}
	saved, err := s.Write("ip 10.0.0.1", empty.Version)
	if err != nil || saved.Text != "ip 10.0.0.1" || saved.Version == "" {
		t.Fatalf("first save = %+v, %v", saved, err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Fatalf("perm = %v", fi.Mode().Perm())
	}

	later := time.Now().Add(time.Minute)
	os.WriteFile(path, []byte("edited in VS Code"), 0o600)
	os.Chtimes(path, later, later)
	if _, err := s.Write("stale", saved.Version); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale save err = %v", err)
	}
	if got, _ := s.Read(); got.Text != "edited in VS Code" {
		t.Fatalf("external edit lost: %q", got.Text)
	}

	if _, err := s.Write(strings.Repeat("x", MaxBytes+1), ""); !errors.Is(err, ErrTooLong) {
		t.Fatalf("too long err = %v", err)
	}
}
