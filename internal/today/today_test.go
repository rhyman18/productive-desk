package today

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadCreatesTemplate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "today.md")
	got, err := New(path, "", "", nil, testLog).Read()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Tasks) != 3 || got.Tasks[0].Text != "Prioritas 1" {
		t.Fatalf("template tasks = %+v", got.Tasks)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("file not created: %v", err)
	}
}

func TestParseAndToggle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "today.md")
	content := "# Today\r\n- [x] Fix refresh token\r\n* [ ] Review PR #142  \r\nnotes here\r\nNext: tulis test\r\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	s := New(path, "", "", nil, testLog)

	got, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Tasks) != 2 || !got.Tasks[0].Done || got.Tasks[1].Done || got.Tasks[1].Text != "Review PR #142" || got.Next != "tulis test" {
		t.Fatalf("parsed = %+v", got)
	}

	got, err = s.Toggle(1, "Review PR #142")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Tasks[1].Done {
		t.Fatalf("task not toggled: %+v", got.Tasks)
	}
	data, _ := os.ReadFile(path)
	want := "# Today\r\n- [x] Fix refresh token\r\n* [x] Review PR #142\r\nnotes here\r\nNext: tulis test\r\n"
	if string(data) != want {
		t.Fatalf("file =\n%q\nwant\n%q", data, want)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o644 {
		t.Fatalf("permissions changed to %v", fi.Mode().Perm())
	}
}

func TestToggleRejectsStaleOrMissingTask(t *testing.T) {
	path := filepath.Join(t.TempDir(), "today.md")
	os.WriteFile(path, []byte("- [ ] One\n"), 0o600)
	s := New(path, "", "", nil, testLog)
	if _, err := s.Toggle(0, "Different"); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale text err = %v", err)
	}
	if _, err := s.Toggle(5, "One"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing index err = %v", err)
	}
}

func TestEditAddRemoveAndNext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "today.md")
	os.WriteFile(path, []byte("# Today\n- [x] One\n- [ ] Two\n\nnotes\nnext: old\n"), 0o600)
	s := New(path, "", "", nil, testLog)

	if _, err := s.Edit(1, "Two", "  Review   PR #142  "); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add("Deploy staging"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remove(0, "One"); err != nil {
		t.Fatal(err)
	}
	got, err := s.SetNext("tulis test")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	want := "# Today\n- [ ] Review PR #142\n- [ ] Deploy staging\n\nnotes\nnext: tulis test\n"
	if string(data) != want {
		t.Fatalf("file =\n%q\nwant\n%q", data, want)
	}
	if len(got.Tasks) != 2 || got.Next != "tulis test" {
		t.Fatalf("parsed = %+v", got)
	}

	if _, err := s.SetNext(""); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); !strings.HasSuffix(string(data), "\nnext:\n") {
		t.Fatalf("cleared next = %q", data)
	}
}

func TestAddIntoEmptyFileKeepsCRLF(t *testing.T) {
	path := filepath.Join(t.TempDir(), "today.md")
	os.WriteFile(path, []byte("# Plan\r\nnext: x\r\n"), 0o600)
	s := New(path, "", "", nil, testLog)
	if _, err := s.Add("First"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if want := "# Plan\r\n- [ ] First\r\nnext: x\r\n"; string(data) != want {
		t.Fatalf("file = %q, want %q", data, want)
	}

	os.WriteFile(path, []byte(""), 0o600)
	if _, err := s.SetNext("later"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add("Only"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "- [ ] Only\nnext: later\n" {
		t.Fatalf("file = %q", data)
	}
}

func TestInvalidText(t *testing.T) {
	path := filepath.Join(t.TempDir(), "today.md")
	os.WriteFile(path, []byte("- [ ] One\n"), 0o600)
	s := New(path, "", "", nil, testLog)
	for _, text := range []string{"", "   ", strings.Repeat("x", 201)} {
		if _, err := s.Add(text); !errors.Is(err, ErrInvalidText) {
			t.Fatalf("Add(%q) err = %v", text, err)
		}
	}
	if _, err := s.Edit(0, "One", "line\nbreak"); err != nil {
		t.Fatalf("newlines should be collapsed, got %v", err)
	}
	if got, _ := s.Read(); got.Tasks[0].Text != "line break" {
		t.Fatalf("text = %q", got.Tasks[0].Text)
	}
}

var testLog = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestRolloverArchivesDoneTasksOnNewDay(t *testing.T) {
	dir := t.TempDir()
	path, done, state := filepath.Join(dir, "today.md"), filepath.Join(dir, "done.md"), filepath.Join(dir, "state.json")
	os.WriteFile(path, []byte("# Plan\n- [x] Fix bug\n- [ ] Review PR\n- [X] Deploy\nnext: write tests\n"), 0o600)
	s := New(path, done, state, nil, testLog)
	day := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)
	s.now = func() time.Time { return day }

	got, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Tasks) != 3 {
		t.Fatalf("first day must not archive anything: %+v", got.Tasks)
	}
	if _, err := os.Stat(done); err == nil {
		t.Fatal("done.md should not exist yet")
	}

	day = day.Add(24 * time.Hour)
	got, err = s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Tasks) != 1 || got.Tasks[0].Text != "Review PR" || got.Tasks[0].Done || got.Next != "write tests" {
		t.Fatalf("after rollover = %+v", got)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "# Plan\n- [ ] Review PR\nnext: write tests\n" {
		t.Fatalf("today.md = %q", data)
	}
	archive, _ := os.ReadFile(done)
	if string(archive) != "# Done\n\n## 2026-12-01\n- [x] Fix bug\n- [x] Deploy\n" {
		t.Fatalf("done.md = %q", archive)
	}

	s.Toggle(0, "Review PR")
	s.Read()
	if again, _ := os.ReadFile(done); string(again) != string(archive) {
		t.Fatalf("same-day reads must not archive again: %q", again)
	}

	day = day.Add(48 * time.Hour)
	s.Read()
	archive, _ = os.ReadFile(done)
	if !strings.HasSuffix(string(archive), "\n## 2026-12-02\n- [x] Review PR\n") {
		t.Fatalf("second rollover = %q", archive)
	}
}

func TestRolloverDisabledWithoutPaths(t *testing.T) {
	path := filepath.Join(t.TempDir(), "today.md")
	os.WriteFile(path, []byte("- [x] Done\n"), 0o600)
	s := New(path, "", "", nil, testLog)
	s.now = func() time.Time { return time.Now().Add(72 * time.Hour) }
	if got, _ := s.Read(); len(got.Tasks) != 1 {
		t.Fatalf("rollover should be off: %+v", got)
	}
}

func TestPromoteNext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "today.md")
	os.WriteFile(path, []byte("- [ ] One\r\nnext:  tulis   test \r\n"), 0o600)
	s := New(path, "", "", nil, testLog)
	got, err := s.Promote()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Tasks) != 2 || got.Tasks[1].Text != "tulis test" || got.Next != "" {
		t.Fatalf("promote = %+v", got)
	}
	if data, _ := os.ReadFile(path); string(data) != "- [ ] One\r\n- [ ] tulis test\r\nnext:\r\n" {
		t.Fatalf("file = %q", data)
	}
	if _, err := s.Promote(); !errors.Is(err, ErrInvalidText) {
		t.Fatalf("empty next err = %v", err)
	}
}

func TestRolloverRetryDoesNotDuplicateDone(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("directory permissions are not enforced for root")
	}
	todayDir, dataDir := t.TempDir(), t.TempDir()
	path, done, state := filepath.Join(todayDir, "today.md"), filepath.Join(dataDir, "done.md"), filepath.Join(dataDir, "state.json")
	os.WriteFile(path, []byte("- [x] Fix bug\n- [ ] Review PR\n"), 0o600)
	s := New(path, done, state, nil, testLog)
	day := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)
	s.now = func() time.Time { return day }
	if _, err := s.Read(); err != nil {
		t.Fatal(err)
	}

	day = day.Add(24 * time.Hour)
	if err := os.Chmod(todayDir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(todayDir, 0o700) })
	s.Read()
	s.Read()
	if err := os.Chmod(todayDir, 0o700); err != nil {
		t.Fatal(err)
	}
	s.Read()

	if archive, _ := os.ReadFile(done); string(archive) != "# Done\n\n## 2026-12-01\n- [x] Fix bug\n" {
		t.Fatalf("done.md = %q", archive)
	}
	if data, _ := os.ReadFile(path); string(data) != "- [ ] Review PR\n" {
		t.Fatalf("today.md = %q", data)
	}
}

type recordEditor struct{ opened []string }

func (r *recordEditor) OpenInEditor(_ context.Context, path string) error {
	r.opened = append(r.opened, path)
	return nil
}

func TestOpenAndOpenDone(t *testing.T) {
	dir := t.TempDir()
	path, done := filepath.Join(dir, "today.md"), filepath.Join(dir, "done.md")
	ed := &recordEditor{}
	s := New(path, done, filepath.Join(dir, "state.json"), ed, testLog)

	if err := s.Open(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("Open must create today.md first: %v", err)
	}
	if err := s.OpenDone(context.Background()); !errors.Is(err, ErrNoHistory) {
		t.Fatalf("OpenDone without done.md = %v, want ErrNoHistory", err)
	}
	if err := os.WriteFile(done, []byte("# Done\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.OpenDone(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(ed.opened) != 2 || ed.opened[0] != path || ed.opened[1] != done {
		t.Fatalf("opened = %q", ed.opened)
	}
	if err := New(path, "", "", ed, testLog).OpenDone(context.Background()); !errors.Is(err, ErrNoHistory) {
		t.Fatalf("OpenDone with history off = %v", err)
	}
}

func TestRolloverArchivesSameDayAgainAfterClockGoesBack(t *testing.T) {
	dir := t.TempDir()
	path, done, state := filepath.Join(dir, "today.md"), filepath.Join(dir, "done.md"), filepath.Join(dir, "state.json")
	os.WriteFile(path, []byte("- [x] Standup\n"), 0o600)
	s := New(path, done, state, nil, testLog)
	day := time.Date(2026, 12, 2, 9, 0, 0, 0, time.Local)
	s.now = func() time.Time { return day }
	s.Read()

	day = day.Add(-24 * time.Hour)
	s.Read()
	day = day.Add(24 * time.Hour)
	s.Read()
	if _, err := s.Add("Standup"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Toggle(0, "Standup"); err != nil {
		t.Fatal(err)
	}
	day = day.Add(24 * time.Hour)
	s.Read()

	archive, _ := os.ReadFile(done)
	if n := strings.Count(string(archive), "## 2026-12-02\n- [x] Standup\n"); n != 2 {
		t.Fatalf("second completion of the same day label was dropped: done.md = %q", archive)
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "Standup") {
		t.Fatalf("today.md = %q", data)
	}
}

// NOTE: reproduces deskd dying after today.md was rewritten but before the day advanced in the
// state file, then the same recurring task being completed again in the same spot, which rebuilds
// today.md byte for byte; that second completion must still be archived.
func TestRolloverStaleMarkerAfterCrashKeepsNewCompletion(t *testing.T) {
	dir := t.TempDir()
	path, done, state := filepath.Join(dir, "today.md"), filepath.Join(dir, "done.md"), filepath.Join(dir, "state.json")
	original := []byte("- [ ] Review PR\n- [x] Standup\nnext: deploy\n")
	os.WriteFile(path, original, 0o600)
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	marker, _ := json.Marshal(rolloverState{Day: "2026-12-01", Archived: archiveKey("2026-12-01", fi, original)})
	os.WriteFile(state, marker, 0o600)
	os.WriteFile(done, []byte("# Done\n\n## 2026-12-01\n- [x] Standup\n"), 0o600)
	if err := writeAtomic(path, []byte("- [ ] Review PR\nnext: deploy\n")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}

	s := New(path, done, state, nil, testLog)
	s.now = func() time.Time { return time.Date(2026, 12, 2, 9, 0, 0, 0, time.Local) }
	if _, err := s.Read(); err != nil {
		t.Fatal(err)
	}
	archive, _ := os.ReadFile(done)
	if n := strings.Count(string(archive), "- [x] Standup"); n != 2 {
		t.Fatalf("new completion lost: done.md = %q", archive)
	}
	if data, _ := os.ReadFile(path); string(data) != "- [ ] Review PR\nnext: deploy\n" {
		t.Fatalf("today.md = %q", data)
	}
}
