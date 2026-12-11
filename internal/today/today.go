package today

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/internal/fsx"
	"app/models"
)

var (
	ErrConflict    = errors.New("task changed since it was read")
	ErrNotFound    = errors.New("task not found")
	ErrInvalidText = errors.New("task text must be 1-200 characters")
	ErrNoHistory   = errors.New("no completed tasks archived yet")
)

const maxText = 200

var template = []string{"Prioritas 1", "Prioritas 2", "Prioritas 3"}

type Task struct {
	Index int    `json:"index"`
	Text  string `json:"text"`
	Done  bool   `json:"done"`
}

type Today struct {
	Tasks []Task `json:"tasks"`
	Next  string `json:"next"`
}

type Editor interface {
	OpenInEditor(ctx context.Context, path string) error
}

type Service struct {
	mu         sync.Mutex
	exportPath string
	editor     Editor
	log        *slog.Logger
	now        func() time.Time
}

// New returns the today list. OpenDone regenerates exportPath, a read-only markdown copy of the
// archive, and opens it in the editor.
func New(exportPath string, editor Editor, log *slog.Logger, now func() time.Time) *Service {
	return &Service{exportPath: exportPath, editor: editor, log: log, now: now}
}

func (s *Service) Read(ctx context.Context) (Today, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rollover(ctx)
	tasks, list, err := load(ctx)
	if err != nil {
		return Today{}, err
	}
	return view(tasks, list), nil
}

func (s *Service) Toggle(ctx context.Context, index int, text string) (Today, error) {
	return s.modify(ctx, func(ctx context.Context, tasks []models.Task, _ *models.TodayList) error {
		t, err := find(tasks, index, text)
		if err != nil {
			return err
		}
		return model.Update(ctx, t, db.Values{"done": !t.Done})
	})
}

func (s *Service) Edit(ctx context.Context, index int, text, newText string) (Today, error) {
	clean, err := cleanText(newText, false)
	if err != nil {
		return Today{}, err
	}
	return s.modify(ctx, func(ctx context.Context, tasks []models.Task, _ *models.TodayList) error {
		t, err := find(tasks, index, text)
		if err != nil {
			return err
		}
		return model.Update(ctx, t, db.Values{"text": clean})
	})
}

func (s *Service) Remove(ctx context.Context, index int, text string) (Today, error) {
	return s.modify(ctx, func(ctx context.Context, tasks []models.Task, _ *models.TodayList) error {
		t, err := find(tasks, index, text)
		if err != nil {
			return err
		}
		return model.Delete(ctx, t)
	})
}

func (s *Service) Add(ctx context.Context, text string) (Today, error) {
	clean, err := cleanText(text, false)
	if err != nil {
		return Today{}, err
	}
	return s.modify(ctx, func(ctx context.Context, tasks []models.Task, _ *models.TodayList) error {
		return add(ctx, tasks, clean)
	})
}

func (s *Service) Promote(ctx context.Context) (Today, error) {
	return s.modify(ctx, func(ctx context.Context, tasks []models.Task, list *models.TodayList) error {
		text, err := cleanText(list.Next, false)
		if err != nil {
			return err
		}
		if err := model.Update(ctx, list, db.Values{"next": ""}); err != nil {
			return err
		}
		return add(ctx, tasks, text)
	})
}

func (s *Service) SetNext(ctx context.Context, text string) (Today, error) {
	clean, err := cleanText(text, true)
	if err != nil {
		return Today{}, err
	}
	return s.modify(ctx, func(ctx context.Context, _ []models.Task, list *models.TodayList) error {
		return model.Update(ctx, list, db.Values{"next": clean})
	})
}

func (s *Service) OpenDone(ctx context.Context) error {
	rows, err := model.Query[models.DoneTask]().OrderBy("id").Get(ctx)
	if err != nil {
		return fmt.Errorf("load done tasks: %w", err)
	}
	if len(rows) == 0 {
		return ErrNoHistory
	}
	if err := fsx.WriteAtomic(s.exportPath, []byte(exportDone(rows)), 0o400); err != nil {
		return err
	}
	return s.editor.OpenInEditor(ctx, s.exportPath)
}

func exportDone(rows []models.DoneTask) string {
	var b strings.Builder
	b.WriteString("# Done\n")
	for i, r := range rows {
		if i == 0 || r.Day != rows[i-1].Day {
			fmt.Fprintf(&b, "\n## %s\n", r.Day)
		}
		fmt.Fprintf(&b, "- [x] %s\n", r.Text)
	}
	return b.String()
}

func (s *Service) modify(ctx context.Context, fn func(context.Context, []models.Task, *models.TodayList) error) (Today, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rollover(ctx)
	return db.TransactionValue(ctx, func(ctx context.Context) (Today, error) {
		tasks, list, err := load(ctx)
		if err != nil {
			return Today{}, err
		}
		if err := fn(ctx, tasks, &list); err != nil {
			return Today{}, err
		}
		if tasks, list, err = load(ctx); err != nil {
			return Today{}, err
		}
		return view(tasks, list), nil
	})
}

// NOTE: runs on the first read or write of a new day. Completed tasks move to done_tasks under the
// last day they were seen, in one transaction; open tasks and the Next line are never touched.
// A failure is logged and the list is served as it is, so the dashboard keeps working.
func (s *Service) rollover(ctx context.Context) {
	day := s.now().Format("2006-01-02")
	err := db.Transaction(ctx, func(ctx context.Context) error {
		list, err := model.Query[models.TodayList]().First(ctx)
		if db.IsNotFound(err) {
			return seed(ctx, day)
		}
		if err != nil {
			return fmt.Errorf("load today list: %w", err)
		}
		if list.Day == day {
			return nil
		}
		if list.Day != "" {
			if err := archive(ctx, list.Day); err != nil {
				return err
			}
		}
		return model.Update(ctx, &list, db.Values{"day": day})
	})
	if err != nil {
		s.log.WarnContext(ctx, "today rollover failed", "err", err)
	}
}

func archive(ctx context.Context, day string) error {
	done, err := model.Query[models.Task]().WhereEq("done", true).OrderBy("position").OrderBy("id").Get(ctx)
	if err != nil {
		return fmt.Errorf("load done tasks: %w", err)
	}
	if len(done) == 0 {
		return nil
	}
	rows := make([]models.DoneTask, len(done))
	for i, t := range done {
		rows[i] = models.DoneTask{Day: day, Text: t.Text}
	}
	if err := model.CreateMany(ctx, rows); err != nil {
		return fmt.Errorf("archive done tasks: %w", err)
	}
	if _, err := model.Query[models.Task]().WhereEq("done", true).Delete(ctx); err != nil {
		return fmt.Errorf("remove archived tasks: %w", err)
	}
	slog.InfoContext(ctx, "archived completed tasks", "count", len(done), "day", day)
	return nil
}

func seed(ctx context.Context, day string) error {
	if err := model.Create(ctx, &models.TodayList{Day: day}); err != nil {
		return fmt.Errorf("create today list: %w", err)
	}
	tasks := make([]models.Task, len(template))
	for i, text := range template {
		tasks[i] = models.Task{Position: i, Text: text}
	}
	if err := model.CreateMany(ctx, tasks); err != nil {
		return fmt.Errorf("create template tasks: %w", err)
	}
	return nil
}

func load(ctx context.Context) ([]models.Task, models.TodayList, error) {
	list, err := model.Query[models.TodayList]().First(ctx)
	if err != nil {
		return nil, models.TodayList{}, fmt.Errorf("load today list: %w", err)
	}
	tasks, err := model.Query[models.Task]().OrderBy("position").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, models.TodayList{}, fmt.Errorf("load tasks: %w", err)
	}
	return tasks, list, nil
}

func view(tasks []models.Task, list models.TodayList) Today {
	t := Today{Tasks: make([]Task, len(tasks)), Next: list.Next}
	for i, row := range tasks {
		t.Tasks[i] = Task{Index: i, Text: row.Text, Done: row.Done}
	}
	return t
}

func find(tasks []models.Task, index int, text string) (*models.Task, error) {
	if index < 0 || index >= len(tasks) {
		return nil, ErrNotFound
	}
	if tasks[index].Text != text {
		return nil, ErrConflict
	}
	return &tasks[index], nil
}

func add(ctx context.Context, tasks []models.Task, text string) error {
	pos := 0
	if n := len(tasks); n > 0 {
		pos = tasks[n-1].Position + 1
	}
	return model.Create(ctx, &models.Task{Position: pos, Text: text})
}

func cleanText(s string, allowEmpty bool) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if (s == "" && !allowEmpty) || utf8.RuneCountInString(s) > maxText {
		return "", ErrInvalidText
	}
	return s, nil
}
