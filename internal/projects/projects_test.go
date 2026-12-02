package projects

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRecentDetectsKindsAndOrdersByActivity(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "hotel-android", "app", "src", "main", "AndroidManifest.xml"), "<manifest/>")
	write(t, filepath.Join(root, "api-go", "go.mod"), "module x")
	write(t, filepath.Join(root, "tv-app", "config.xml"), `<widget xmlns:tizen="http://tizen.org/ns/widgets"/>`)
	write(t, filepath.Join(root, "tv-app", "package.json"), "{}")
	write(t, filepath.Join(root, "web", "package.json"), `{"dependencies":{"vue":"^3"}}`)
	write(t, filepath.Join(root, ".hidden", "go.mod"), "module h")
	write(t, filepath.Join(root, "README.md"), "x")

	base := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for i, name := range []string{"web", "tv-app", "hotel-android", "api-go"} {
		ts := base.Add(time.Duration(i) * time.Hour)
		os.Chtimes(filepath.Join(root, name), ts, ts)
	}
	write(t, filepath.Join(root, "web", ".git", "index"), "")
	late := base.Add(48 * time.Hour)
	os.Chtimes(filepath.Join(root, "web", ".git", "index"), late, late)
	os.Chtimes(filepath.Join(root, "web"), base, base)

	got, err := New(root, 3, nil, nil).Recent()
	if err != nil {
		t.Fatal(err)
	}
	want := []struct{ name, kind string }{{"web", "vue"}, {"api-go", "go"}, {"hotel-android", "android"}}
	if len(got) != len(want) {
		t.Fatalf("got %d projects: %+v", len(got), got)
	}
	for i, w := range want {
		if got[i].Name != w.name || got[i].Kind != w.kind {
			t.Fatalf("project %d = %+v, want %+v", i, got[i], w)
		}
	}

	all, _ := (&Service{root: root, limit: 10, ttl: 0, now: time.Now}).Recent()
	for _, p := range all {
		if p.Name == "tv-app" && p.Kind != "tizen" {
			t.Fatalf("tv-app kind = %q", p.Kind)
		}
	}
}

func TestHiddenProjects(t *testing.T) {
	root := t.TempDir()
	base := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for i, name := range []string{"old-api", "a", "b", "noisy", "c"} {
		write(t, filepath.Join(root, name, "go.mod"), "module x")
		ts := base.Add(time.Duration(i) * time.Hour)
		os.Chtimes(filepath.Join(root, name), ts, ts)
	}

	got, err := New(root, 3, []string{"noisy"}, nil).Recent()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range got {
		names = append(names, p.Name)
	}
	if want := "c b a"; strings.Join(names, " ") != want {
		t.Fatalf("projects = %v, want %s", names, want)
	}
}

func TestPathValidation(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "api", "go.mod"), "module x")
	write(t, filepath.Join(root, "file.txt"), "x")
	s := New(root, 5, nil, nil)

	if p, err := s.Path("api"); err != nil || p != filepath.Join(root, "api") {
		t.Fatalf("valid path = %q, %v", p, err)
	}
	for _, name := range []string{"", "../etc", "a/b", `a\b`, ".git", ".."} {
		if _, err := s.Path(name); !errors.Is(err, ErrInvalid) {
			t.Fatalf("Path(%q) err = %v, want ErrInvalid", name, err)
		}
	}
	for _, name := range []string{"missing", "file.txt"} {
		if _, err := s.Path(name); !errors.Is(err, ErrNotFound) {
			t.Fatalf("Path(%q) err = %v, want ErrNotFound", name, err)
		}
	}
}

func TestGitBranch(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "on-branch", ".git", "HEAD"), "ref: refs/heads/fix/tts-sby\n")
	write(t, filepath.Join(root, "detached", ".git", "HEAD"), "9fceb02d0ae598e95dc970b74767f19372d61af8\n")
	write(t, filepath.Join(root, "worktree", ".git"), "gitdir: /elsewhere\n")
	os.MkdirAll(filepath.Join(root, "plain"), 0o755)

	for dir, want := range map[string]string{"on-branch": "fix/tts-sby", "detached": "9fceb02", "worktree": "", "plain": ""} {
		if got := gitBranch(filepath.Join(root, dir)); got != want {
			t.Fatalf("%s branch = %q, want %q", dir, got, want)
		}
	}
}

func TestRecentEmptyRootIsEmptyList(t *testing.T) {
	got, err := New(t.TempDir(), 5, nil, nil).Recent()
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("Recent() = %#v, %v; want empty non-nil list", got, err)
	}
}

type recordEditor struct{ opened []string }

func (r *recordEditor) OpenInEditor(_ context.Context, path string) error {
	r.opened = append(r.opened, path)
	return nil
}

func TestOpenValidatesBeforeEditor(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "api-go", "go.mod"), "module x")
	ed := &recordEditor{}
	s := New(root, 5, nil, ed)
	if err := s.Open(context.Background(), "../etc"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Open(../etc) = %v", err)
	}
	if err := s.Open(context.Background(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Open(missing) = %v", err)
	}
	if err := s.Open(context.Background(), "api-go"); err != nil {
		t.Fatal(err)
	}
	if len(ed.opened) != 1 || ed.opened[0] != filepath.Join(root, "api-go") {
		t.Fatalf("opened = %q", ed.opened)
	}
}
