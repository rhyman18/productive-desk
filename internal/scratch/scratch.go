package scratch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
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
	mu sync.Mutex
}

func New() *Service { return &Service{} }

func (s *Service) Read(ctx context.Context) (Note, error) {
	row, err := model.Query[models.Note]().First(ctx)
	if db.IsNotFound(err) {
		return Note{}, nil
	}
	if err != nil {
		return Note{}, fmt.Errorf("load scratchpad: %w", err)
	}
	return view(row), nil
}

// NOTE: a save must name the version it was based on, so a second dashboard (Plash and a browser
// tab) cannot silently overwrite what the first one saved in the meantime.
func (s *Service) Write(ctx context.Context, text, version string) (Note, error) {
	if len(text) > MaxBytes {
		return Note{}, ErrTooLong
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return db.TransactionValue(ctx, func(ctx context.Context) (Note, error) {
		row, err := model.Query[models.Note]().First(ctx)
		switch {
		case db.IsNotFound(err):
			if version != "" {
				return Note{}, ErrConflict
			}
			row = models.Note{Text: text, Version: 1}
			if err := model.Create(ctx, &row); err != nil {
				return Note{}, fmt.Errorf("save scratchpad: %w", err)
			}
		case err != nil:
			return Note{}, fmt.Errorf("load scratchpad: %w", err)
		default:
			if version != strconv.FormatInt(row.Version, 10) {
				return Note{}, ErrConflict
			}
			if err := model.Update(ctx, &row, db.Values{"text": text, "version": row.Version + 1}); err != nil {
				return Note{}, fmt.Errorf("save scratchpad: %w", err)
			}
		}
		slog.DebugContext(ctx, "scratchpad saved", "bytes", len(text))
		return view(row), nil
	})
}

func view(row models.Note) Note {
	return Note{Text: row.Text, Version: strconv.FormatInt(row.Version, 10)}
}
