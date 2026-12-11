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

	"app/models"
)

var (
	ErrConflict    = errors.New("task changed since it was read")
	ErrNotFound    = errors.New("task not found")
	ErrInvalidText = errors.New("task text must be 1-200 characters")
)

const (
	maxText            = 200
	HistoryDaysPerPage = 3
)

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

type DoneTask struct {
	ID   int64  `json:"id"`
	Text string `json:"text"`
}

type Day struct {
	Day   string     `json:"day"`
	Tasks []DoneTask `json:"tasks"`
}

// NOTE: Search matches part of a task's text and ignores case for ASCII letters only, as SQLite's
// lower() does; From and To are inclusive YYYY-MM-DD dates or empty; Page is 1-based.
type HistoryQuery struct {
	Search string
	From   string
	To     string
	Page   int
}

type HistoryPage struct {
	Days      []Day `json:"days"`
	Page      int   `json:"page"`
	Pages     int   `json:"pages"`
	TaskCount int   `json:"taskCount"`
	DayCount  int   `json:"dayCount"`
}

type Service struct {
	mu  sync.Mutex
	log *slog.Logger
	now func() time.Time
}

func New(log *slog.Logger, now func() time.Time) *Service {
	return &Service{log: log, now: now}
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

// NOTE: rolls the list over first, so the tasks finished yesterday show even before the dashboard
// has read today's list. A page beyond the last one is served as the last page.
func (s *Service) History(ctx context.Context, q HistoryQuery) (HistoryPage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rollover(ctx)
	return db.TransactionValue(ctx, func(ctx context.Context) (HistoryPage, error) {
		matching := func() *model.Builder[models.DoneTask] {
			b := model.Query[models.DoneTask]()
			if q.Search != "" {
				b = b.WhereRaw("instr(lower(text), lower(?)) > 0", q.Search)
			}
			if q.From != "" {
				b = b.Where("day", ">=", q.From)
			}
			if q.To != "" {
				b = b.Where("day", "<=", q.To)
			}
			return b
		}
		page := HistoryPage{Days: []Day{}}
		var err error
		if page.TaskCount, err = matching().Count(ctx); err != nil {
			return HistoryPage{}, fmt.Errorf("count done tasks: %w", err)
		}
		if page.DayCount, err = matching().CountDistinct(ctx, "day"); err != nil {
			return HistoryPage{}, fmt.Errorf("count done days: %w", err)
		}
		page.Pages = max(1, (page.DayCount+HistoryDaysPerPage-1)/HistoryDaysPerPage)
		page.Page = min(max(q.Page, 1), page.Pages)
		days, err := matching().Distinct().OrderByDesc("day").Limit(HistoryDaysPerPage).Offset((page.Page - 1) * HistoryDaysPerPage).Pluck[string](ctx, "day")
		if err != nil {
			return HistoryPage{}, fmt.Errorf("load done days: %w", err)
		}
		if len(days) == 0 {
			return page, nil
		}
		rows, err := matching().WhereIn("day", days).OrderByDesc("day").OrderBy("id").Get(ctx)
		if err != nil {
			return HistoryPage{}, fmt.Errorf("load done tasks: %w", err)
		}
		for _, r := range rows {
			if n := len(page.Days); n == 0 || page.Days[n-1].Day != r.Day {
				page.Days = append(page.Days, Day{Day: r.Day})
			}
			last := &page.Days[len(page.Days)-1]
			last.Tasks = append(last.Tasks, DoneTask{ID: r.ID, Text: r.Text})
		}
		return page, nil
	})
}

func (s *Service) EditDone(ctx context.Context, id int64, text string) error {
	clean, err := cleanText(text, false)
	if err != nil {
		return err
	}
	row, err := model.Query[models.DoneTask]().Find(ctx, id)
	if db.IsNotFound(err) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("load done task: %w", err)
	}
	if err := model.Update(ctx, &row, db.Values{"text": clean}); err != nil {
		return fmt.Errorf("edit done task: %w", err)
	}
	s.log.InfoContext(ctx, "done task edited", "id", id, "day", row.Day)
	return nil
}

func (s *Service) RemoveDone(ctx context.Context, id int64) error {
	n, err := model.Query[models.DoneTask]().WhereEq("id", id).Delete(ctx)
	if err != nil {
		return fmt.Errorf("delete done task: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	s.log.InfoContext(ctx, "done task deleted", "id", id)
	return nil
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
