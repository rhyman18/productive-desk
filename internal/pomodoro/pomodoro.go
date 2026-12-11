package pomodoro

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

type Mode string

const (
	Focus      Mode = "focus"
	ShortBreak Mode = "short_break"
	LongBreak  Mode = "long_break"
)

type Status string

const (
	Idle    Status = "idle"
	Running Status = "running"
	Paused  Status = "paused"
)

const (
	SessionsPerCycle = 4
	maxPhase         = 3 * time.Hour
	maxExtend        = 30 * time.Minute
	defaultPreset    = 1
)

var (
	ErrInvalid = errors.New("invalid pomodoro request")
	ErrNoState = errors.New("no saved pomodoro state")
)

type Preset struct {
	Label     string
	Focus     time.Duration
	Break     time.Duration
	LongBreak time.Duration
}

var Presets = []Preset{
	{Label: "25/5", Focus: 25 * time.Minute, Break: 5 * time.Minute, LongBreak: 15 * time.Minute},
	{Label: "50/10", Focus: 50 * time.Minute, Break: 10 * time.Minute, LongBreak: 20 * time.Minute},
	{Label: "90/20", Focus: 90 * time.Minute, Break: 20 * time.Minute, LongBreak: 30 * time.Minute},
}

func (p Preset) duration(m Mode) time.Duration {
	switch m {
	case ShortBreak:
		return p.Break
	case LongBreak:
		return p.LongBreak
	default:
		return p.Focus
	}
}

type State struct {
	Preset    int           `json:"preset"`
	Mode      Mode          `json:"mode"`
	Status    Status        `json:"status"`
	Total     time.Duration `json:"total"`
	Remaining time.Duration `json:"remaining"`
	EndsAt    time.Time     `json:"endsAt"`
	Sessions  int           `json:"sessions"`
	Day       string        `json:"day"`
}

type View struct {
	Preset      int        `json:"preset"`
	Presets     []string   `json:"presets"`
	Mode        Mode       `json:"mode"`
	Status      Status     `json:"status"`
	TotalMs     int64      `json:"totalMs"`
	RemainingMs int64      `json:"remainingMs"`
	EndsAt      *time.Time `json:"endsAt,omitempty"`
	Sessions    int        `json:"sessions"`
	CyclePos    int        `json:"cyclePos"`
}

type Hooks interface {
	FocusStarted(until time.Time)
	FocusStopped()
	Notify(title, message string)
}

type Store interface {
	Load(ctx context.Context) (State, error)
	Save(ctx context.Context, st State) error
}

type effect func(Hooks)

type Service struct {
	mu         sync.Mutex
	st         State
	loaded     bool
	loadFailed bool
	store      Store
	hooks      Hooks
	now        func() time.Time
	log        *slog.Logger
}

func New(store Store, hooks Hooks, log *slog.Logger, now func() time.Time) *Service {
	return &Service{st: initial(defaultPreset), store: store, hooks: hooks, now: now, log: log}
}

// NOTE: the saved state is read on first use, not in New, because services are built before
// migrations run and a request's database transaction only exists in its ctx. A failed read is
// retried on the next call and nothing is saved until one succeeds, so a passing error (such as a
// canceled request) never replaces the saved timer with a fresh one.
func (s *Service) load(ctx context.Context) error {
	if s.loaded {
		return nil
	}
	st, err := s.store.Load(ctx)
	switch {
	case errors.Is(err, ErrNoState):
		st = initial(defaultPreset)
	case err != nil:
		if !s.loadFailed {
			s.loadFailed = true
			s.log.Warn("pomodoro state unreadable, retrying", "err", err)
		}
		return err
	case !st.valid():
		s.log.Warn("pomodoro state invalid, starting fresh")
		st = initial(defaultPreset)
	}
	s.st, s.loaded = st, true
	return nil
}

func initial(preset int) State {
	d := Presets[preset].Focus
	return State{Preset: preset, Mode: Focus, Status: Idle, Total: d, Remaining: d}
}

func (st State) valid() bool {
	if st.Preset < 0 || st.Preset >= len(Presets) || st.Total <= 0 {
		return false
	}
	switch st.Mode {
	case Focus, ShortBreak, LongBreak:
	default:
		return false
	}
	switch st.Status {
	case Idle, Paused:
		return st.Remaining >= 0
	case Running:
		return !st.EndsAt.IsZero()
	}
	return false
}

func (s *Service) View(ctx context.Context) View {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if s.load(ctx) == nil && s.rollover(now) {
		s.save(ctx)
	}
	return s.view(now)
}

func (s *Service) Tick(ctx context.Context) {
	s.mu.Lock()
	if s.load(ctx) != nil {
		s.mu.Unlock()
		return
	}
	now := s.now()
	changed := s.rollover(now)
	var effs []effect
	if s.st.Status == Running && !now.Before(s.st.EndsAt) {
		effs = s.complete(now)
		changed = true
	}
	if changed {
		s.save(ctx)
	}
	s.mu.Unlock()
	s.run(effs)
}

func (s *Service) Start(ctx context.Context) (View, error) { return s.mutate(ctx, s.start) }

func (s *Service) Pause(ctx context.Context) (View, error) { return s.mutate(ctx, s.pause) }

func (s *Service) Toggle(ctx context.Context) (View, error) {
	return s.mutate(ctx, func(st *State, now time.Time) ([]effect, error) {
		if st.Status == Running {
			return s.pause(st, now)
		}
		return s.start(st, now)
	})
}

func (s *Service) start(st *State, now time.Time) ([]effect, error) {
	if st.Status == Running {
		return nil, nil
	}
	st.EndsAt = now.Add(st.Remaining)
	st.Status = Running
	s.log.Info("pomodoro started", "mode", st.Mode, "ends_at", st.EndsAt.Format(time.Kitchen))
	if st.Mode == Focus {
		until := st.EndsAt
		return []effect{func(h Hooks) { h.FocusStarted(until) }}, nil
	}
	return nil, nil
}

func (s *Service) pause(st *State, now time.Time) ([]effect, error) {
	if st.Status != Running {
		return nil, nil
	}
	st.Remaining = max(st.EndsAt.Sub(now), 0)
	st.EndsAt = time.Time{}
	st.Status = Paused
	s.log.Info("pomodoro paused", "mode", st.Mode, "remaining", st.Remaining.Round(time.Second))
	return focusStopped(st.Mode), nil
}

func (s *Service) Extend(ctx context.Context, d time.Duration) (View, error) {
	return s.mutate(ctx, func(st *State, now time.Time) ([]effect, error) {
		if d <= 0 || d > maxExtend || st.Total+d > maxPhase {
			return nil, fmt.Errorf("%w: extend by %s", ErrInvalid, d)
		}
		st.Total += d
		if st.Status == Running {
			st.EndsAt = st.EndsAt.Add(d)
		} else {
			st.Remaining += d
		}
		s.log.Info("pomodoro extended", "by", d, "mode", st.Mode)
		return nil, nil
	})
}

func (s *Service) Skip(ctx context.Context) (View, error) {
	return s.mutate(ctx, func(st *State, now time.Time) ([]effect, error) {
		effs := stoppedIfRunningFocus(st)
		next := Focus
		if st.Mode == Focus {
			next = ShortBreak
		}
		s.log.Info("pomodoro skipped", "from", st.Mode, "to", next)
		st.Mode = next
		st.reset()
		return effs, nil
	})
}

func (s *Service) Reset(ctx context.Context) (View, error) {
	return s.mutate(ctx, func(st *State, now time.Time) ([]effect, error) {
		effs := stoppedIfRunningFocus(st)
		st.reset()
		s.log.Info("pomodoro reset", "mode", st.Mode)
		return effs, nil
	})
}

func (s *Service) SetPreset(ctx context.Context, i int) (View, error) {
	return s.mutate(ctx, func(st *State, now time.Time) ([]effect, error) {
		if i < 0 || i >= len(Presets) {
			return nil, fmt.Errorf("%w: preset %d", ErrInvalid, i)
		}
		effs := stoppedIfRunningFocus(st)
		st.Preset = i
		st.reset()
		s.log.Info("pomodoro preset changed", "preset", Presets[i].Label)
		return effs, nil
	})
}

func (st *State) reset() {
	st.Status = Idle
	st.Total = Presets[st.Preset].duration(st.Mode)
	st.Remaining = st.Total
	st.EndsAt = time.Time{}
}

func (s *Service) mutate(ctx context.Context, fn func(*State, time.Time) ([]effect, error)) (View, error) {
	s.mu.Lock()
	if err := s.load(ctx); err != nil {
		s.mu.Unlock()
		return View{}, err
	}
	now := s.now()
	s.rollover(now)
	before := s.st
	effs, err := fn(&s.st, now)
	if err != nil {
		s.st = before
		s.mu.Unlock()
		return View{}, err
	}
	s.save(ctx)
	v := s.view(now)
	s.mu.Unlock()
	s.run(effs)
	return v, nil
}

func (s *Service) complete(now time.Time) []effect {
	st := &s.st
	p := Presets[st.Preset]
	if st.Mode == Focus {
		st.Sessions++
		next := ShortBreak
		if st.Sessions%SessionsPerCycle == 0 {
			next = LongBreak
		}
		st.Mode = next
		st.Total = p.duration(next)
		st.Remaining = 0
		st.Status = Running
		st.EndsAt = now.Add(st.Total)
		msg := fmt.Sprintf("Sesi ke-%d beres. Break %d menit dimulai.", st.Sessions, int(st.Total.Minutes()))
		s.log.Info("focus session completed", "sessions_today", st.Sessions, "break", st.Total)
		return []effect{
			func(h Hooks) { h.FocusStopped() },
			func(h Hooks) { h.Notify("Focus selesai", msg) },
		}
	}
	st.Mode = Focus
	st.reset()
	s.log.Info("break completed")
	return []effect{func(h Hooks) { h.Notify("Break selesai", "Siap fokus lagi? Tekan Start di desktop.") }}
}

func (s *Service) rollover(now time.Time) bool {
	day := now.Format("2006-01-02")
	if s.st.Day == day {
		return false
	}
	s.st.Day = day
	s.st.Sessions = 0
	return true
}

func (s *Service) view(now time.Time) View {
	st := s.st
	remaining := st.Remaining
	var endsAt *time.Time
	if st.Status == Running {
		remaining = max(st.EndsAt.Sub(now), 0)
		e := st.EndsAt
		endsAt = &e
	}
	labels := make([]string, len(Presets))
	for i, p := range Presets {
		labels[i] = p.Label
	}
	cycle := st.Sessions % SessionsPerCycle
	if st.Mode == LongBreak {
		cycle = SessionsPerCycle
	}
	return View{
		Preset:      st.Preset,
		Presets:     labels,
		Mode:        st.Mode,
		Status:      st.Status,
		TotalMs:     st.Total.Milliseconds(),
		RemainingMs: remaining.Milliseconds(),
		EndsAt:      endsAt,
		Sessions:    st.Sessions,
		CyclePos:    cycle,
	}
}

func (s *Service) save(ctx context.Context) {
	if err := s.store.Save(ctx, s.st); err != nil {
		s.log.Error("save pomodoro state failed", "err", err)
	}
}

func (s *Service) run(effs []effect) {
	for _, e := range effs {
		e(s.hooks)
	}
}

func focusStopped(m Mode) []effect {
	if m != Focus {
		return nil
	}
	return []effect{func(h Hooks) { h.FocusStopped() }}
}

func stoppedIfRunningFocus(st *State) []effect {
	if st.Status != Running {
		return nil
	}
	return focusStopped(st.Mode)
}

type DBStore struct{}

const stateID = 1

func (DBStore) Load(ctx context.Context) (State, error) {
	row, err := model.Find[models.PomodoroState](ctx, stateID)
	if db.IsNotFound(err) {
		return State{}, ErrNoState
	}
	if err != nil {
		return State{}, fmt.Errorf("load pomodoro state: %w", err)
	}
	st := State{
		Preset:    row.Preset,
		Mode:      Mode(row.Mode),
		Status:    Status(row.Status),
		Total:     time.Duration(row.TotalMs) * time.Millisecond,
		Remaining: time.Duration(row.RemainingMs) * time.Millisecond,
		Sessions:  row.Sessions,
		Day:       row.Day,
	}
	if row.EndsAt != nil {
		st.EndsAt = row.EndsAt.Local()
	}
	return st, nil
}

func (DBStore) Save(ctx context.Context, st State) error {
	row := models.PomodoroState{
		ID:          stateID,
		Preset:      st.Preset,
		Mode:        string(st.Mode),
		Status:      string(st.Status),
		TotalMs:     st.Total.Milliseconds(),
		RemainingMs: st.Remaining.Milliseconds(),
		Sessions:    st.Sessions,
		Day:         st.Day,
	}
	if !st.EndsAt.IsZero() {
		row.EndsAt = &st.EndsAt
	}
	if _, err := model.Upsert(ctx, []models.PomodoroState{row}, []string{"id"}); err != nil {
		return fmt.Errorf("save pomodoro state: %w", err)
	}
	return nil
}
