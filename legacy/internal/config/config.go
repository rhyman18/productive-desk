package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"desk/internal/fsx"
)

type App struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Path        string `json:"path"`
	Icon        string `json:"icon"`
	Group       string `json:"group"`
	MuteInFocus bool   `json:"muteInFocus,omitempty"`
}

type Folder struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
	Icon string `json:"icon"`
}

type Service struct {
	Name string `json:"name"`
	Port int    `json:"port"`
}

type Config struct {
	Port             int       `json:"port"`
	ProjectsRoot     string    `json:"projectsRoot"`
	ProjectsLimit    int       `json:"projectsLimit"`
	HiddenProjects   []string  `json:"hiddenProjects"`
	TodayFile        string    `json:"todayFile"`
	DoneFile         string    `json:"doneFile"`
	EditorApp        string    `json:"editorApp"`
	FocusOnShortcut  string    `json:"focusOnShortcut"`
	FocusOffShortcut string    `json:"focusOffShortcut"`
	CalendarID       string    `json:"calendarId"`
	HolidayCalendar  string    `json:"holidayCalendarId"`
	Folders          []Folder  `json:"folders"`
	Apps             []App     `json:"apps"`
	AdbPath          string    `json:"adbPath"`
	ScrcpyPath       string    `json:"scrcpyPath"`
	ApkInstallScript string    `json:"apkInstallScript"`
	Services         []Service `json:"services"`
	DockerSocket     string    `json:"dockerSocket"`
	ScratchFile      string    `json:"scratchFile"`
}

var idPattern = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

func Dir() (string, error) {
	if d := os.Getenv("DESK_HOME"); d != "" {
		return d, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	return filepath.Join(home, ".config", "desk"), nil
}

func Default() Config {
	return Config{
		Port:             7777,
		ProjectsRoot:     "~/Work/Codebase",
		ProjectsLimit:    5,
		HiddenProjects:   []string{"aptacomv2"},
		TodayFile:        "~/.config/desk/today.md",
		DoneFile:         "~/.config/desk/done.md",
		EditorApp:        "/Applications/Visual Studio Code.app",
		FocusOnShortcut:  "Desk Focus On",
		FocusOffShortcut: "Desk Focus Off",
		CalendarID:       "primary",
		HolidayCalendar:  "id.indonesian#holiday@group.v.calendar.google.com",
		Folders: []Folder{
			{ID: "codebase", Name: "Codebase", Path: "~/Work/Codebase", Icon: "folder-git-2"},
			{ID: "catatan", Name: "Catatan", Path: "~/Work/Catatan", Icon: "notebook-pen"},
			{ID: "dokumentasi", Name: "Dokumentasi", Path: "~/Work/Dokumentasi", Icon: "book-open"},
			{ID: "logskerja", Name: "LogsKerja", Path: "~/Work/LogsKerja", Icon: "scroll-text"},
		},
		Apps: []App{
			{ID: "terminal", Name: "Terminal", Path: "/System/Applications/Utilities/Terminal.app", Icon: "terminal", Group: "dev"},
			{ID: "vscode", Name: "VS Code", Path: "/Applications/Visual Studio Code.app", Icon: "code-xml", Group: "dev"},
			{ID: "android-studio", Name: "Android Studio", Path: "/Applications/Android Studio.app", Icon: "smartphone", Group: "dev"},
			{ID: "claude", Name: "Claude", Path: "/Applications/Claude.app", Icon: "sparkles", Group: "dev"},
			{ID: "chrome", Name: "Chrome", Path: "/Applications/Google Chrome.app", Icon: "globe", Group: "web"},
			{ID: "netbird", Name: "NetBird", Path: "/Applications/NetBird.app", Icon: "waypoints", Group: "web"},
			{ID: "whatsapp", Name: "WhatsApp", Path: "/Applications/WhatsApp.app", Icon: "message-circle", Group: "chat", MuteInFocus: true},
			{ID: "slack", Name: "Slack", Path: "/Applications/Slack.app", Icon: "hash", Group: "chat", MuteInFocus: true},
		},
		AdbPath:    "~/Library/Android/sdk/platform-tools/adb",
		ScrcpyPath: "/opt/homebrew/bin/scrcpy",
		Services: []Service{
			{Name: "MySQL", Port: 3306},
			{Name: "PostgreSQL", Port: 5432},
			{Name: "Redis", Port: 6379},
		},
		DockerSocket: "/var/run/docker.sock",
		ScratchFile:  "~/.config/desk/scratchpad.md",
	}
}

func Load(dir string) (cfg Config, created bool, err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Config{}, false, fmt.Errorf("create config dir: %w", err)
	}
	path := filepath.Join(dir, "config.json")

	cfg = Default()
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		out, merr := json.MarshalIndent(cfg, "", "  ")
		if merr != nil {
			return Config{}, false, fmt.Errorf("encode default config: %w", merr)
		}
		if werr := fsx.WriteAtomic(path, append(out, '\n'), 0o600); werr != nil {
			return Config{}, false, fmt.Errorf("write default config: %w", werr)
		}
		created = true
	case err != nil:
		return Config{}, false, fmt.Errorf("read config: %w", err)
	default:
		if err := json.Unmarshal(data, &cfg); err != nil {
			return Config{}, false, fmt.Errorf("parse %s: %w", path, err)
		}
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return Config{}, false, fmt.Errorf("resolve home dir: %w", err)
	}
	cfg.expand(home)
	if err := cfg.Validate(); err != nil {
		return Config{}, false, fmt.Errorf("invalid %s: %w", path, err)
	}
	return cfg, created, nil
}

func (c *Config) expand(home string) {
	c.ProjectsRoot = expandHome(c.ProjectsRoot, home)
	c.TodayFile = expandHome(c.TodayFile, home)
	c.DoneFile = expandHome(c.DoneFile, home)
	c.EditorApp = expandHome(c.EditorApp, home)
	c.AdbPath = expandHome(c.AdbPath, home)
	c.ScrcpyPath = expandHome(c.ScrcpyPath, home)
	c.ApkInstallScript = expandHome(c.ApkInstallScript, home)
	c.ScratchFile = expandHome(c.ScratchFile, home)
	c.DockerSocket = expandHome(c.DockerSocket, home)
	for i := range c.Folders {
		c.Folders[i].Path = expandHome(c.Folders[i].Path, home)
	}
	for i := range c.Apps {
		c.Apps[i].Path = expandHome(c.Apps[i].Path, home)
	}
}

func expandHome(p, home string) string {
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	return p
}

func (c Config) Validate() error {
	if c.Port < 1024 || c.Port > 65535 {
		return fmt.Errorf("port must be between 1024 and 65535")
	}
	if c.ProjectsLimit < 1 || c.ProjectsLimit > 20 {
		return fmt.Errorf("projectsLimit must be between 1 and 20")
	}
	for name, p := range map[string]string{"projectsRoot": c.ProjectsRoot, "todayFile": c.TodayFile, "doneFile": c.DoneFile, "editorApp": c.EditorApp, "adbPath": c.AdbPath, "scrcpyPath": c.ScrcpyPath, "scratchFile": c.ScratchFile, "dockerSocket": c.DockerSocket} {
		if !filepath.IsAbs(p) {
			return fmt.Errorf("%s must be an absolute path or start with ~/", name)
		}
	}
	if c.ApkInstallScript != "" && !filepath.IsAbs(c.ApkInstallScript) {
		return fmt.Errorf("apkInstallScript must be an absolute path or start with ~/")
	}
	for _, name := range c.HiddenProjects {
		if name == "" || name != filepath.Base(name) || strings.HasPrefix(name, ".") {
			return fmt.Errorf("project name %q in hiddenProjects must be a plain folder name", name)
		}
	}
	if c.CalendarID == "" {
		return fmt.Errorf("calendarId is required")
	}

	seen := map[string]bool{}
	for _, a := range c.Apps {
		if !idPattern.MatchString(a.ID) || seen["app:"+a.ID] {
			return fmt.Errorf("app id %q must be unique and match %s", a.ID, idPattern)
		}
		if a.Name == "" || !filepath.IsAbs(a.Path) {
			return fmt.Errorf("app %q needs a name and an absolute path", a.ID)
		}
		seen["app:"+a.ID] = true
	}
	for _, f := range c.Folders {
		if !idPattern.MatchString(f.ID) || seen["folder:"+f.ID] {
			return fmt.Errorf("folder id %q must be unique and match %s", f.ID, idPattern)
		}
		if f.Name == "" || !filepath.IsAbs(f.Path) {
			return fmt.Errorf("folder %q needs a name and an absolute path", f.ID)
		}
		seen["folder:"+f.ID] = true
	}
	for _, s := range c.Services {
		if s.Name == "" || len(s.Name) > 40 || s.Port < 1 || s.Port > 65535 {
			return fmt.Errorf("service %q needs a name (max 40 chars) and a port between 1 and 65535", s.Name)
		}
	}
	return nil
}

func Token(dir string) (string, error) {
	path := filepath.Join(dir, "token")
	data, err := os.ReadFile(path)
	if err == nil {
		if t := strings.TrimSpace(string(data)); len(t) >= 32 {
			return t, nil
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("read token: %w", err)
	}

	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	t := hex.EncodeToString(buf)
	if err := fsx.WriteAtomic(path, []byte(t+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("write token: %w", err)
	}
	return t, nil
}
