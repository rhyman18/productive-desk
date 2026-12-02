package today

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"desk/internal/fsx"
)

var (
	ErrConflict    = errors.New("today file changed since it was read")
	ErrNotFound    = errors.New("task not found")
	ErrInvalidText = errors.New("task text must be 1-200 characters")
	ErrNoHistory   = errors.New("no completed tasks archived yet")
)

var (
	taskRe = regexp.MustCompile(`^(\s*[-*]\s+\[)([ xX])(\]\s+)(.+?)\s*$`)
	nextRe = regexp.MustCompile(`(?i)^\s*next:\s*(.*?)\s*$`)
)

const maxText = 200

const template = "- [ ] Prioritas 1\n- [ ] Prioritas 2\n- [ ] Prioritas 3\nnext:\n"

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
	path      string
	donePath  string
	statePath string
	editor    Editor
	log       *slog.Logger
	now       func() time.Time
	mu        sync.Mutex
}

func New(path, donePath, statePath string, editor Editor, log *slog.Logger) *Service {
	return &Service{path: path, donePath: donePath, statePath: statePath, editor: editor, log: log, now: time.Now}
}

func (s *Service) Open(ctx context.Context) error {
	if _, err := s.Read(); err != nil {
		return err
	}
	return s.editor.OpenInEditor(ctx, s.path)
}

func (s *Service) OpenDone(ctx context.Context) error {
	if s.donePath == "" {
		return ErrNoHistory
	}
	if _, err := os.Stat(s.donePath); errors.Is(err, fs.ErrNotExist) {
		return ErrNoHistory
	} else if err != nil {
		return fmt.Errorf("stat done file: %w", err)
	}
	return s.editor.OpenInEditor(ctx, s.donePath)
}

func (s *Service) Read() (Today, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rollover()
	data, err := s.load()
	if err != nil {
		return Today{}, err
	}
	return parse(data), nil
}

func (s *Service) Toggle(index int, text string) (Today, error) {
	return s.modify(func(lines []string, eol string) ([]string, error) {
		i, m, err := findTask(lines, index, text)
		if err != nil {
			return nil, err
		}
		mark := "x"
		if m[2] != " " {
			mark = " "
		}
		lines[i] = m[1] + mark + m[3] + m[4] + eol
		return lines, nil
	})
}

func (s *Service) Edit(index int, text, newText string) (Today, error) {
	clean, err := cleanText(newText, false)
	if err != nil {
		return Today{}, err
	}
	return s.modify(func(lines []string, eol string) ([]string, error) {
		i, m, err := findTask(lines, index, text)
		if err != nil {
			return nil, err
		}
		lines[i] = m[1] + m[2] + m[3] + clean + eol
		return lines, nil
	})
}

func (s *Service) Remove(index int, text string) (Today, error) {
	return s.modify(func(lines []string, _ string) ([]string, error) {
		i, _, err := findTask(lines, index, text)
		if err != nil {
			return nil, err
		}
		return append(lines[:i], lines[i+1:]...), nil
	})
}

func (s *Service) Add(text string) (Today, error) {
	clean, err := cleanText(text, false)
	if err != nil {
		return Today{}, err
	}
	return s.modify(func(lines []string, eol string) ([]string, error) {
		return insert(lines, taskInsertAt(lines), "- [ ] "+clean+eol), nil
	})
}

func (s *Service) Promote() (Today, error) {
	return s.modify(func(lines []string, eol string) ([]string, error) {
		i := nextLine(lines)
		if i < 0 {
			return nil, ErrInvalidText
		}
		m := nextRe.FindStringSubmatch(strings.TrimSuffix(lines[i], "\r"))
		text, err := cleanText(m[1], false)
		if err != nil {
			return nil, err
		}
		lines[i] = "next:" + eol
		return insert(lines, taskInsertAt(lines), "- [ ] "+text+eol), nil
	})
}

func (s *Service) SetNext(text string) (Today, error) {
	clean, err := cleanText(text, true)
	if err != nil {
		return Today{}, err
	}
	line := strings.TrimSpace("next: " + clean)
	return s.modify(func(lines []string, eol string) ([]string, error) {
		if i := nextLine(lines); i >= 0 {
			lines[i] = line + eol
			return lines, nil
		}
		return insert(lines, contentEnd(lines), line+eol), nil
	})
}

func (s *Service) modify(fn func(lines []string, eol string) ([]string, error)) (Today, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rollover()
	data, err := s.load()
	if err != nil {
		return Today{}, err
	}
	eol := ""
	if strings.Contains(string(data), "\r\n") {
		eol = "\r"
	}
	lines, err := fn(strings.Split(string(data), "\n"), eol)
	if err != nil {
		return Today{}, err
	}
	out := []byte(strings.Join(lines, "\n"))
	if err := writeAtomic(s.path, out); err != nil {
		return Today{}, err
	}
	return parse(out), nil
}

func findTask(lines []string, index int, text string) (int, []string, error) {
	n := -1
	for i, raw := range lines {
		m := taskRe.FindStringSubmatch(strings.TrimSuffix(raw, "\r"))
		if m == nil {
			continue
		}
		if n++; n != index {
			continue
		}
		if m[4] != text {
			return 0, nil, ErrConflict
		}
		return i, m, nil
	}
	return 0, nil, ErrNotFound
}

// NOTE: runs on the first read or write of a new day. Completed tasks move to done.md under the
// last day they were seen; open tasks and the Next line are never touched automatically.
func (s *Service) rollover() {
	if s.donePath == "" || s.statePath == "" {
		return
	}
	today := s.now().Format("2006-01-02")
	var state rolloverState
	if data, err := os.ReadFile(s.statePath); err == nil {
		if err := json.Unmarshal(data, &state); err != nil {
			s.log.Warn("today state unreadable, resetting", "err", err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		s.log.Warn("read today state failed", "err", err)
		return
	}
	if state.Day == today {
		return
	}
	if state.Day != "" {
		if err := s.archiveDone(&state); err != nil {
			s.log.Warn("archive completed tasks failed", "err", err)
			return
		}
	}
	state.Day, state.Archived = today, ""
	if err := s.saveState(state); err != nil {
		s.log.Warn("write today state failed", "err", err)
	}
}

type rolloverState struct {
	Day      string `json:"day"`
	Archived string `json:"archived,omitempty"`
}

// NOTE: the key covers the file's identity (device, inode, mtime, size) as well as its bytes, so it
// only matches a today.md nothing has written to since the append. deskd's own rewrite renames in a
// new inode and an editor's save changes the mtime, so even a byte-identical rebuild never matches.
func archiveKey(day string, fi fs.FileInfo, data []byte) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%d\n%d\n", day, fi.ModTime().UnixNano(), fi.Size())
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		fmt.Fprintf(h, "%d:%d\n", st.Dev, st.Ino)
	}
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

func (s *Service) saveState(st rolloverState) error {
	data, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("encode today state: %w", err)
	}
	return writeAtomic(s.statePath, data)
}

// NOTE: done.md is appended before today.md is rewritten, so a failed rewrite never loses tasks.
// A retry skips the append only while today.md is the very file it was appended from; if that
// cannot be proven the entry is appended again, because a duplicate line beats a lost task.
func (s *Service) archiveDone(state *rolloverState) error {
	data, err := s.load()
	if err != nil {
		return err
	}
	key := ""
	if fi, err := os.Stat(s.path); err == nil {
		key = archiveKey(state.Day, fi, data)
	}
	var keep, done []string
	for _, raw := range strings.Split(string(data), "\n") {
		if m := taskRe.FindStringSubmatch(strings.TrimSuffix(raw, "\r")); m != nil && m[2] != " " {
			done = append(done, "- [x] "+m[4])
			continue
		}
		keep = append(keep, raw)
	}
	if len(done) == 0 {
		return nil
	}

	if key == "" || state.Archived != key {
		if err := s.appendDone("\n## " + state.Day + "\n" + strings.Join(done, "\n") + "\n"); err != nil {
			return err
		}
		state.Archived = key
		if err := s.saveState(*state); err != nil {
			s.log.Warn("write today state failed", "err", err)
		}
	}
	if err := writeAtomic(s.path, []byte(strings.Join(keep, "\n"))); err != nil {
		return err
	}
	s.log.Info("archived completed tasks", "count", len(done), "day", state.Day, "done_file", s.donePath)
	return nil
}

func (s *Service) appendDone(entry string) error {
	if err := os.MkdirAll(filepath.Dir(s.donePath), 0o700); err != nil {
		return fmt.Errorf("create done dir: %w", err)
	}
	f, err := os.OpenFile(s.donePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open done file: %w", err)
	}
	if fi, err := f.Stat(); err == nil && fi.Size() == 0 {
		entry = "# Done\n" + entry
	}
	if _, err := f.WriteString(entry); err != nil {
		f.Close()
		return fmt.Errorf("append done file: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close done file: %w", err)
	}
	return nil
}

func taskInsertAt(lines []string) int {
	at := -1
	for i, raw := range lines {
		if taskRe.MatchString(strings.TrimSuffix(raw, "\r")) {
			at = i + 1
		}
	}
	if at < 0 {
		at = nextLine(lines)
	}
	if at < 0 {
		at = contentEnd(lines)
	}
	return at
}

func nextLine(lines []string) int {
	for i, raw := range lines {
		if nextRe.MatchString(strings.TrimSuffix(raw, "\r")) {
			return i
		}
	}
	return -1
}

// NOTE: a file that ends with a newline splits into a trailing "" element; new lines go before it.
func contentEnd(lines []string) int {
	if n := len(lines); n > 0 && lines[n-1] == "" {
		return n - 1
	}
	return len(lines)
}

func insert(lines []string, at int, line string) []string {
	lines = append(lines, "")
	copy(lines[at+1:], lines[at:])
	lines[at] = line
	return lines
}

func cleanText(s string, allowEmpty bool) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if (s == "" && !allowEmpty) || utf8.RuneCountInString(s) > maxText {
		return "", ErrInvalidText
	}
	return s, nil
}

func (s *Service) load() ([]byte, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		if err := writeAtomic(s.path, []byte(template)); err != nil {
			return nil, fmt.Errorf("create today file: %w", err)
		}
		return []byte(template), nil
	}
	if err != nil {
		return nil, fmt.Errorf("read today file: %w", err)
	}
	return data, nil
}

func parse(data []byte) Today {
	t := Today{Tasks: []Task{}}
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSuffix(raw, "\r")
		if m := taskRe.FindStringSubmatch(line); m != nil {
			t.Tasks = append(t.Tasks, Task{Index: len(t.Tasks), Text: m[4], Done: m[2] != " "})
			continue
		}
		if m := nextRe.FindStringSubmatch(line); m != nil && t.Next == "" {
			t.Next = m[1]
		}
	}
	return t
}

// NOTE: today.md is also edited by hand, so a rewrite keeps whatever mode the user gave it.
func writeAtomic(path string, data []byte) error {
	perm := fs.FileMode(0o600)
	if fi, err := os.Stat(path); err == nil {
		perm = fi.Mode().Perm()
	}
	return fsx.WriteAtomic(path, data, perm)
}
