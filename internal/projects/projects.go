package projects

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalid  = errors.New("invalid project name")
	ErrNotFound = errors.New("project not found")
)

type Project struct {
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	Modified time.Time `json:"modified"`
	Branch   string    `json:"branch,omitempty"`
}

type Editor interface {
	OpenInEditor(ctx context.Context, path string) error
}

type Service struct {
	root   string
	limit  int
	hidden map[string]bool
	editor Editor
	ttl    time.Duration
	now    func() time.Time

	mu     sync.Mutex
	cached []Project
	at     time.Time
}

func New(root string, limit int, hidden []string, editor Editor) *Service {
	return &Service{root: root, limit: limit, hidden: toSet(hidden), editor: editor, ttl: 30 * time.Second, now: time.Now}
}

func (s *Service) Open(ctx context.Context, name string) error {
	path, err := s.Path(name)
	if err != nil {
		return err
	}
	return s.editor.OpenInEditor(ctx, path)
}

func toSet(names []string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, n := range names {
		set[n] = true
	}
	return set
}

func (s *Service) Recent() ([]Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cached != nil && s.now().Sub(s.at) < s.ttl {
		return s.cached, nil
	}

	entries, err := os.ReadDir(s.root)
	if err != nil {
		return nil, fmt.Errorf("read projects root: %w", err)
	}
	res := []Project{}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || s.hidden[e.Name()] {
			continue
		}
		dir := filepath.Join(s.root, e.Name())
		res = append(res, Project{Name: e.Name(), Kind: detectKind(dir), Modified: lastActivity(dir), Branch: gitBranch(dir)})
	}
	sort.SliceStable(res, func(i, j int) bool { return res[i].Modified.After(res[j].Modified) })
	if len(res) > s.limit {
		res = res[:s.limit]
	}
	s.cached, s.at = res, s.now()
	return res, nil
}

func (s *Service) Path(name string) (string, error) {
	if name == "" || name != filepath.Base(name) || strings.HasPrefix(name, ".") || strings.ContainsAny(name, `/\`) {
		return "", ErrInvalid
	}
	p := filepath.Join(s.root, name)
	fi, err := os.Stat(p)
	if err != nil || !fi.IsDir() {
		return "", ErrNotFound
	}
	return p, nil
}

// shortcut: a .git file (worktree or submodule) shows no branch; follow its gitdir if those need one.
func gitBranch(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, ".git", "HEAD"))
	if err != nil {
		return ""
	}
	head := strings.TrimSpace(string(data))
	if ref, ok := strings.CutPrefix(head, "ref: refs/heads/"); ok {
		return ref
	}
	if len(head) >= 7 && !strings.ContainsAny(head, " :") {
		return head[:7]
	}
	return ""
}

// NOTE: directory mtime only changes when entries are added or removed, so git's index/HEAD
// (touched by VS Code's git integration on open and commit) are a better "recently worked on" signal.
func lastActivity(dir string) time.Time {
	var latest time.Time
	for _, p := range []string{dir, filepath.Join(dir, ".git", "index"), filepath.Join(dir, ".git", "HEAD")} {
		if fi, err := os.Stat(p); err == nil && fi.ModTime().After(latest) {
			latest = fi.ModTime()
		}
	}
	return latest
}

func detectKind(dir string) string {
	has := func(rel string) bool {
		_, err := os.Stat(filepath.Join(dir, rel))
		return err == nil
	}
	switch {
	case has("app/src/main/AndroidManifest.xml") || has("src/main/AndroidManifest.xml"):
		return "android"
	case has("pubspec.yaml"):
		return "flutter"
	case has("config.xml") && fileContains(filepath.Join(dir, "config.xml"), "tizen"):
		return "tizen"
	case has("go.mod"):
		return "go"
	case has("artisan"):
		return "laravel"
	case has("composer.json"):
		return "php"
	case has("package.json"):
		if fileContains(filepath.Join(dir, "package.json"), `"vue"`) {
			return "vue"
		}
		return "js"
	case has("build.gradle") || has("build.gradle.kts") || has("settings.gradle") || has("settings.gradle.kts"):
		return "gradle"
	}
	return ""
}

func fileContains(path, needle string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 256<<10))
	if err != nil {
		return false
	}
	return bytes.Contains(bytes.ToLower(data), []byte(strings.ToLower(needle)))
}
