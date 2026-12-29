// Package claude reads the two files that an hourly scheduled task in the Claude app writes to the
// desk config dir: claude-usage.json (plan limits) and claude-board.json (the board's saved state).
package claude

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

const (
	usageFile = "claude-usage.json"
	boardFile = "claude-board.json"

	// NOTE: the board syncs hourly and the scheduled task copies it hourly, so 2 hours old is normal.
	staleAfter = 3 * time.Hour
	doneFor    = 7 * 24 * time.Hour
)

var (
	ErrNotFound = errors.New("thread not found")

	threadPattern = regexp.MustCompile(`^cmsg_[A-Za-z0-9]{1,100}$`)
	stateRank     = map[string]int{"blocked": 0, "review_ready": 0, "failed": 0, "stopped": 0, "working": 1, "done": 2}
)

type Status struct {
	Limits   []Limit    `json:"limits"`
	LimitsAt *time.Time `json:"limitsAt"`
	Tasks    []Task     `json:"tasks"`
	TasksAt  *time.Time `json:"tasksAt"`
	Stale    bool       `json:"stale"`
	Linked   bool       `json:"linked"`
}

type Limit struct {
	Name     string    `json:"name"`
	Used     int       `json:"used"`
	ResetsAt time.Time `json:"resetsAt"`
	Expired  bool      `json:"expired"`
}

type Task struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	State     string    `json:"state"`
	Where     string    `json:"where"`
	Step      string    `json:"step"`
	StepsDone int       `json:"stepsDone"`
	Steps     int       `json:"steps"`
	NeedsYou  bool      `json:"needsYou"`
	LastAt    time.Time `json:"lastAt"`
}

type Launcher interface {
	Open(ctx context.Context, args ...string) error
}

type Service struct {
	dir      string
	project  string
	launcher Launcher
	log      *slog.Logger
	now      func() time.Time
}

func New(dir, project string, l Launcher, now func() time.Time, log *slog.Logger) *Service {
	return &Service{dir: dir, project: project, launcher: l, log: log, now: now}
}

// Read returns what it could read from both files, along with an error for a file it couldn't. A
// file that isn't there yet is not an error.
func (s *Service) Read() (Status, error) {
	st := Status{Limits: []Limit{}, Tasks: []Task{}, Linked: s.project != ""}
	err := errors.Join(s.readUsage(&st), s.readBoard(&st))
	st.Stale = s.old(st.LimitsAt) || s.old(st.TasksAt)
	return st, err
}

func (s *Service) Open(ctx context.Context, id string) error {
	st, err := s.Read()
	if err != nil {
		s.log.Warn("claude data unavailable", "err", err)
	}
	if !st.Linked || !slices.ContainsFunc(st.Tasks, func(t Task) bool { return t.ID == id }) {
		return ErrNotFound
	}
	s.log.Info("open claude thread", "thread", id)
	return s.launcher.Open(ctx, "https://claude.ai/code/project/"+url.PathEscape(s.project)+"?thread="+url.QueryEscape(id))
}

func (s *Service) old(at *time.Time) bool { return at != nil && s.now().Sub(*at) > staleAfter }

func (s *Service) readUsage(st *Status) error {
	type window struct {
		PercentUsed float64   `json:"percentUsed"`
		ResetsAt    time.Time `json:"resetsAt"`
	}
	var file struct {
		Five *window `json:"five"`
		Week *window `json:"week"`
	}
	at, err := readFile(filepath.Join(s.dir, usageFile), &file)
	if at == nil || err != nil {
		return err
	}
	st.LimitsAt = at
	for _, l := range []struct {
		name string
		w    *window
	}{{"5-hour limit", file.Five}, {"Weekly limit", file.Week}} {
		if l.w != nil && l.w.PercentUsed >= 0 {
			st.Limits = append(st.Limits, Limit{Name: l.name, Used: int(l.w.PercentUsed), ResetsAt: l.w.ResetsAt, Expired: !l.w.ResetsAt.After(s.now())})
		}
	}
	return nil
}

func (s *Service) readBoard(st *Status) error {
	var file struct {
		Data struct {
			TasksAt *time.Time `json:"tasksAt"`
			Threads []struct {
				ID     string    `json:"id"`
				Title  string    `json:"title"`
				State  string    `json:"state"`
				Where  string    `json:"where"`
				LastAt time.Time `json:"lastAt"`
				Steps  []struct {
					Text  string `json:"t"`
					State string `json:"s"`
				} `json:"steps"`
			} `json:"threads"`
		} `json:"data"`
	}
	if at, err := readFile(filepath.Join(s.dir, boardFile), &file); at == nil || err != nil {
		return err
	}
	st.TasksAt = file.Data.TasksAt
	for _, th := range file.Data.Threads {
		rank, known := stateRank[th.State]
		if !known || !threadPattern.MatchString(th.ID) || (th.State == "done" && s.now().Sub(th.LastAt) > doneFor) {
			continue
		}
		t := Task{ID: th.ID, Title: th.Title, State: th.State, Where: th.Where, Steps: len(th.Steps), NeedsYou: rank == 0, LastAt: th.LastAt}
		for _, step := range th.Steps {
			switch {
			case step.State == "done":
				t.StepsDone++
			case step.State == "doing" && t.Step == "":
				t.Step = step.Text
			}
		}
		st.Tasks = append(st.Tasks, t)
	}
	slices.SortStableFunc(st.Tasks, func(a, b Task) int {
		return cmp.Or(cmp.Compare(stateRank[a.State], stateRank[b.State]), b.LastAt.Compare(a.LastAt))
	})
	return nil
}

// readFile returns the file's modification time, or nil when there is no file.
func readFile(path string, v any) (*time.Time, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read claude data: %w", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read claude data: %w", err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		return nil, fmt.Errorf("parse %s: %w", filepath.Base(path), err)
	}
	at := info.ModTime()
	return &at, nil
}
