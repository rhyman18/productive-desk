package pomodoro

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var bg = context.Background()

type memStore struct {
	st  State
	has bool
}

func (m *memStore) Load(context.Context) (State, error) {
	if !m.has {
		return State{}, ErrNoState
	}
	return m.st, nil
}

func (m *memStore) Save(_ context.Context, s State) error {
	m.st, m.has = s, true
	return nil
}

type recHooks struct{ calls []string }

func (r *recHooks) FocusStarted(time.Time) { r.calls = append(r.calls, "on") }
func (r *recHooks) FocusStopped()          { r.calls = append(r.calls, "off") }
func (r *recHooks) Notify(title, _ string) { r.calls = append(r.calls, "notify:"+title) }

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTestService(t *testing.T) (*Service, *memStore, *recHooks, *clock) {
	t.Helper()
	store := &memStore{}
	hooks := &recHooks{}
	clk := &clock{t: time.Date(2026, 11, 30, 9, 0, 0, 0, time.Local)}
	return New(store, hooks, slog.New(slog.NewTextHandler(io.Discard, nil)), clk.now), store, hooks, clk
}

func mustFn(t *testing.T) func(View, error) View {
	return func(v View, err error) View {
		t.Helper()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return v
	}
}

func TestStartPauseResume(t *testing.T) {
	must := mustFn(t)
	s, _, hooks, clk := newTestService(t)

	v := must(s.Start(bg))
	if v.Status != Running || v.RemainingMs != (50*time.Minute).Milliseconds() {
		t.Fatalf("after start: %+v", v)
	}
	clk.advance(10 * time.Minute)
	v = must(s.Pause(bg))
	if v.Status != Paused || v.RemainingMs != (40*time.Minute).Milliseconds() {
		t.Fatalf("after pause: %+v", v)
	}
	clk.advance(5 * time.Minute)
	v = must(s.Toggle(bg))
	if v.Status != Running || !v.EndsAt.Equal(clk.t.Add(40*time.Minute)) {
		t.Fatalf("after resume: %+v", v)
	}
	if want := []string{"on", "off", "on"}; !reflect.DeepEqual(hooks.calls, want) {
		t.Fatalf("hooks = %v, want %v", hooks.calls, want)
	}
}

func TestFocusCompletionStartsBreakAutomatically(t *testing.T) {
	must := mustFn(t)
	s, _, hooks, clk := newTestService(t)
	must(s.Start(bg))
	clk.advance(50 * time.Minute)
	s.Tick(bg)

	v := s.View(bg)
	if v.Mode != ShortBreak || v.Status != Running || v.Sessions != 1 || v.TotalMs != (10*time.Minute).Milliseconds() {
		t.Fatalf("after focus completion: %+v", v)
	}
	if want := []string{"on", "off", "notify:Focus selesai"}; !reflect.DeepEqual(hooks.calls, want) {
		t.Fatalf("hooks = %v, want %v", hooks.calls, want)
	}

	clk.advance(10 * time.Minute)
	s.Tick(bg)
	v = s.View(bg)
	if v.Mode != Focus || v.Status != Idle || v.RemainingMs != (50*time.Minute).Milliseconds() {
		t.Fatalf("after break completion: %+v", v)
	}
}

func TestLongBreakAfterFourSessions(t *testing.T) {
	must := mustFn(t)
	s, _, _, clk := newTestService(t)
	for i := 1; i <= 4; i++ {
		must(s.Start(bg))
		clk.advance(50 * time.Minute)
		s.Tick(bg)
		v := s.View(bg)
		if i < 4 {
			if v.Mode != ShortBreak || v.CyclePos != i {
				t.Fatalf("session %d: %+v", i, v)
			}
			clk.advance(10 * time.Minute)
			s.Tick(bg)
			continue
		}
		if v.Mode != LongBreak || v.CyclePos != SessionsPerCycle || v.TotalMs != (20*time.Minute).Milliseconds() {
			t.Fatalf("session 4: %+v", v)
		}
	}
}

func TestExtendLimits(t *testing.T) {
	must := mustFn(t)
	s, _, _, clk := newTestService(t)
	must(s.Start(bg))
	v := must(s.Extend(bg, 10*time.Minute))
	if v.TotalMs != (60*time.Minute).Milliseconds() || !v.EndsAt.Equal(clk.t.Add(60*time.Minute)) {
		t.Fatalf("after extend: %+v", v)
	}
	for _, d := range []time.Duration{0, -time.Minute, 31 * time.Minute} {
		if _, err := s.Extend(bg, d); !errors.Is(err, ErrInvalid) {
			t.Fatalf("extend %s: err = %v, want ErrInvalid", d, err)
		}
	}
	for range 12 {
		s.Extend(bg, 10*time.Minute)
	}
	if v := s.View(bg); v.TotalMs > maxPhase.Milliseconds() {
		t.Fatalf("total exceeded max phase: %d", v.TotalMs)
	}
}

func TestSkipAndPreset(t *testing.T) {
	must := mustFn(t)
	s, _, hooks, _ := newTestService(t)
	must(s.Start(bg))
	v := must(s.Skip(bg))
	if v.Mode != ShortBreak || v.Status != Idle || v.Sessions != 0 {
		t.Fatalf("after skip: %+v", v)
	}
	v = must(s.SetPreset(bg, 0))
	if v.Preset != 0 || v.TotalMs != (5*time.Minute).Milliseconds() {
		t.Fatalf("after preset: %+v", v)
	}
	if _, err := s.SetPreset(bg, len(Presets)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid preset err = %v", err)
	}
	if want := []string{"on", "off"}; !reflect.DeepEqual(hooks.calls, want) {
		t.Fatalf("hooks = %v, want %v", hooks.calls, want)
	}
}

func TestDayRolloverResetsSessions(t *testing.T) {
	must := mustFn(t)
	s, _, _, clk := newTestService(t)
	must(s.Start(bg))
	clk.advance(50 * time.Minute)
	s.Tick(bg)
	if s.View(bg).Sessions != 1 {
		t.Fatal("expected one session")
	}
	clk.advance(24 * time.Hour)
	if got := s.View(bg).Sessions; got != 0 {
		t.Fatalf("sessions after rollover = %d", got)
	}
}

func TestRestoresPersistedState(t *testing.T) {
	must := mustFn(t)
	s, store, _, clk := newTestService(t)
	must(s.Start(bg))

	restored := New(store, &recHooks{}, slog.New(slog.NewTextHandler(io.Discard, nil)), clk.now)
	if v := restored.View(bg); v.Status != Running || v.Mode != Focus {
		t.Fatalf("restored: %+v", v)
	}

	store.st.Mode = "bogus"
	fresh := New(store, &recHooks{}, slog.New(slog.NewTextHandler(io.Discard, nil)), clk.now)
	if v := fresh.View(bg); v.Status != Idle || v.Preset != defaultPreset {
		t.Fatalf("invalid state should reset: %+v", v)
	}
}

type flakyStore struct {
	memStore
	fail  bool
	saves int
}

func (f *flakyStore) Load(ctx context.Context) (State, error) {
	if f.fail {
		return State{}, errors.New("database is locked")
	}
	return f.memStore.Load(ctx)
}

func (f *flakyStore) Save(ctx context.Context, st State) error {
	f.saves++
	return f.memStore.Save(ctx, st)
}

func TestFailedLoadRetriesWithoutOverwritingSavedState(t *testing.T) {
	must := mustFn(t)
	s, store, _, clk := newTestService(t)
	must(s.Start(bg))

	flaky := &flakyStore{memStore: *store, fail: true}
	restored := New(flaky, &recHooks{}, slog.New(slog.NewTextHandler(io.Discard, nil)), clk.now)
	if v := restored.View(bg); v.Status != Idle {
		t.Fatalf("unreadable state should show the default timer: %+v", v)
	}
	restored.Tick(bg)
	if _, err := restored.Toggle(bg); err == nil {
		t.Fatal("toggle must fail while the saved state cannot be read")
	}
	if flaky.saves != 0 {
		t.Fatalf("saved %d times before the state was read", flaky.saves)
	}

	flaky.fail = false
	if v := restored.View(bg); v.Status != Running || v.Mode != Focus {
		t.Fatalf("after a successful retry: %+v", v)
	}
}

type countHooks struct{ on, off atomic.Int32 }

func (c *countHooks) FocusStarted(time.Time) { c.on.Add(1) }
func (c *countHooks) FocusStopped()          { c.off.Add(1) }
func (c *countHooks) Notify(string, string)  {}

func TestToggleIsAtomic(t *testing.T) {
	hooks := &countHooks{}
	at := time.Date(2026, 11, 30, 9, 0, 0, 0, time.Local)
	s := New(&memStore{}, hooks, slog.New(slog.NewTextHandler(io.Discard, nil)), func() time.Time { return at })

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 250 {
				if _, err := s.Toggle(bg); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	if got := hooks.on.Load() + hooks.off.Load(); got != 2000 || s.View(bg).Status != Paused {
		t.Fatalf("hooks fired %d times (want 2000), status %s", got, s.View(bg).Status)
	}
}
