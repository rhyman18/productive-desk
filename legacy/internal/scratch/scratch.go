package scratch

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"strconv"
	"sync"

	"desk/internal/fsx"
)

const MaxBytes = 8 << 10

var (
	ErrConflict = errors.New("scratchpad changed elsewhere")
	ErrTooLong  = errors.New("scratchpad too long")
)

type Note struct {
	Text    string `json:"text"`
	Version string `json:"version"`
}

type Service struct {
	path string
	log  *slog.Logger
	mu   sync.Mutex
}

func New(path string, log *slog.Logger) *Service {
	return &Service{path: path, log: log}
}

func (s *Service) Read() (Note, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read()
}

// NOTE: the version is the file's mtime, so a save based on an older read is rejected instead of
// overwriting edits made in another editor in the meantime.
func (s *Service) Write(text, version string) (Note, error) {
	if len(text) > MaxBytes {
		return Note{}, ErrTooLong
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.read()
	if err != nil {
		return Note{}, err
	}
	if cur.Version != version {
		return Note{}, ErrConflict
	}
	if err := fsx.WriteAtomic(s.path, []byte(text), 0o600); err != nil {
		return Note{}, err
	}
	s.log.Debug("scratchpad saved", "bytes", len(text))
	return s.read()
}

func (s *Service) read() (Note, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return Note{}, nil
	}
	if err != nil {
		return Note{}, fmt.Errorf("read scratchpad: %w", err)
	}
	fi, err := os.Stat(s.path)
	if err != nil {
		return Note{}, fmt.Errorf("stat scratchpad: %w", err)
	}
	return Note{Text: string(data), Version: strconv.FormatInt(fi.ModTime().UnixNano(), 10)}, nil
}
