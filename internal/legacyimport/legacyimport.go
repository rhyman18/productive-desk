// Package legacyimport copies the state files of the file-based deskd into the database.
package legacyimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/internal/calendar"
	"app/internal/pomodoro"
	"app/internal/ssh"
	"app/models"
)

var (
	taskRe = regexp.MustCompile(`^(\s*[-*]\s+\[)([ xX])(\]\s+)(.+?)\s*$`)
	nextRe = regexp.MustCompile(`(?i)^\s*next:\s*(.*?)\s*$`)
)

type Result struct {
	Source string
	Detail string
}

type step struct {
	source string
	path   string
	tables []string
	load   func(ctx context.Context, data []byte) (string, error)
}

// Run imports every legacy file found in dir. A source whose tables already hold rows is skipped
// unless force is set, in which case those rows are replaced. The files are only read.
func Run(ctx context.Context, dir string, force bool) ([]Result, error) {
	paths, err := legacyPaths(dir)
	if err != nil {
		return nil, err
	}
	steps := []step{
		{"pomodoro", filepath.Join(dir, "pomodoro.json"), []string{"pomodoro_states"}, importPomodoro},
		{"today", paths.today, []string{"today_lists", "tasks"}, importToday(rolloverDay(dir))},
		{"done", paths.done, []string{"done_tasks"}, importDone},
		{"scratchpad", paths.scratch, []string{"notes"}, importScratch},
		{"ssh", filepath.Join(dir, "ssh.json"), []string{"ssh_hosts"}, importSSH},
		{"google token", filepath.Join(dir, "google-token.json"), []string{"google_tokens"}, importToken},
	}
	var out []Result
	for _, st := range steps {
		detail, err := st.run(ctx, force)
		if err != nil {
			return out, fmt.Errorf("import %s from %s: %w", st.source, st.path, err)
		}
		out = append(out, Result{Source: st.source, Detail: detail})
	}
	return out, nil
}

func (st step) run(ctx context.Context, force bool) (string, error) {
	data, err := os.ReadFile(st.path)
	if errors.Is(err, fs.ErrNotExist) {
		return "no " + st.path + ", skipped", nil
	}
	if err != nil {
		return "", err
	}
	return db.TransactionValue(ctx, func(ctx context.Context) (string, error) {
		n, err := db.Table(st.tables[0]).Count(ctx)
		if err != nil {
			return "", fmt.Errorf("count %s: %w", st.tables[0], err)
		}
		if n > 0 && !force {
			return fmt.Sprintf("skipped, %s already has data (--force replaces it)", st.tables[0]), nil
		}
		for _, table := range st.tables {
			if _, err := db.Table(table).Delete(ctx); err != nil {
				return "", fmt.Errorf("clear %s: %w", table, err)
			}
		}
		return st.load(ctx, data)
	})
}

type files struct{ today, done, scratch string }

// NOTE: the file-based deskd let config.json move today.md, done.md and scratchpad.md elsewhere;
// the current config ignores those keys, so they are read here from the raw file.
func legacyPaths(dir string) (files, error) {
	var keys struct {
		Today   string `json:"todayFile"`
		Done    string `json:"doneFile"`
		Scratch string `json:"scratchFile"`
	}
	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return files{}, fmt.Errorf("read config.json: %w", err)
	}
	if err == nil {
		if err := json.Unmarshal(data, &keys); err != nil {
			return files{}, fmt.Errorf("parse config.json: %w", err)
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return files{}, fmt.Errorf("resolve home dir: %w", err)
	}
	pick := func(p, name string) string {
		switch {
		case p == "":
			return filepath.Join(dir, name)
		case strings.HasPrefix(p, "~/"):
			return filepath.Join(home, p[2:])
		}
		return p
	}
	return files{pick(keys.Today, "today.md"), pick(keys.Done, "done.md"), pick(keys.Scratch, "scratchpad.md")}, nil
}

// rolloverDay is the day the old today.md was last rolled over, so tasks finished that day are
// archived under it on the first read of a new day.
func rolloverDay(dir string) string {
	var st struct {
		Day string `json:"day"`
	}
	if data, err := os.ReadFile(filepath.Join(dir, "today-state.json")); err == nil {
		_ = json.Unmarshal(data, &st)
	}
	return st.Day
}

func importPomodoro(ctx context.Context, data []byte) (string, error) {
	var st pomodoro.State
	if err := json.Unmarshal(data, &st); err != nil {
		return "", fmt.Errorf("parse: %w", err)
	}
	if err := (pomodoro.DBStore{}).Save(ctx, st); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s, %s, %d session(s) on %s", st.Mode, st.Status, st.Sessions, st.Day), nil
}

func importToday(day string) func(context.Context, []byte) (string, error) {
	return func(ctx context.Context, data []byte) (string, error) {
		list := models.TodayList{Day: day}
		var tasks []models.Task
		dropped := 0
		for _, raw := range strings.Split(string(data), "\n") {
			line := strings.TrimSuffix(raw, "\r")
			if m := taskRe.FindStringSubmatch(line); m != nil {
				tasks = append(tasks, models.Task{Position: len(tasks), Text: m[4], Done: m[2] != " "})
				continue
			}
			if m := nextRe.FindStringSubmatch(line); m != nil {
				if list.Next == "" {
					list.Next = m[1]
				}
				continue
			}
			if strings.TrimSpace(line) != "" {
				dropped++
			}
		}
		if err := model.Create(ctx, &list); err != nil {
			return "", err
		}
		if len(tasks) > 0 {
			if err := model.CreateMany(ctx, tasks); err != nil {
				return "", err
			}
		}
		detail := fmt.Sprintf("%d task(s), next %q", len(tasks), list.Next)
		if dropped > 0 {
			detail += fmt.Sprintf(", %d other line(s) such as headings or notes not imported", dropped)
		}
		return detail, nil
	}
}

func importDone(ctx context.Context, data []byte) (string, error) {
	var rows []models.DoneTask
	day, days := "", 0
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSuffix(raw, "\r")
		if d, ok := strings.CutPrefix(strings.TrimSpace(line), "## "); ok {
			day = strings.TrimSpace(d)
			days++
			continue
		}
		if m := taskRe.FindStringSubmatch(line); m != nil {
			rows = append(rows, models.DoneTask{Day: day, Text: m[4]})
		}
	}
	if len(rows) > 0 {
		if err := model.CreateMany(ctx, rows); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%d task(s) across %d day(s)", len(rows), days), nil
}

func importScratch(ctx context.Context, data []byte) (string, error) {
	if err := model.Create(ctx, &models.Note{Text: string(data), Version: 1}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d byte(s)", len(data)), nil
}

func importSSH(ctx context.Context, data []byte) (string, error) {
	var hosts []ssh.Host
	if err := json.Unmarshal(data, &hosts); err != nil {
		return "", fmt.Errorf("parse: %w", err)
	}
	if err := (ssh.DBStore{}).Save(ctx, hosts); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d host(s)", len(hosts)), nil
}

func importToken(ctx context.Context, data []byte) (string, error) {
	var t calendar.Token
	if err := json.Unmarshal(data, &t); err != nil {
		return "", fmt.Errorf("parse: %w", err)
	}
	if t.RefreshToken == "" {
		return "", errors.New("token has no refresh_token")
	}
	if err := (calendar.DBStore{}).Save(ctx, t); err != nil {
		return "", err
	}
	return "saved", nil
}
