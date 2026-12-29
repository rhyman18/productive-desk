package macos

import (
	"context"
	"strings"

	"app/internal/execx"
)

type Mac struct {
	Run execx.Runner
}

func (m Mac) Open(ctx context.Context, args ...string) error {
	_, err := m.Run.Run(ctx, "open", args...)
	return err
}

// NOTE: title and message are passed as argv, never interpolated into the AppleScript source.
func (m Mac) Notify(ctx context.Context, title, message string) error {
	_, err := m.Run.Run(ctx, "osascript",
		"-e", "on run argv",
		"-e", `display notification (item 2 of argv) with title (item 1 of argv) sound name "Glass"`,
		"-e", "end run",
		title, message)
	return err
}

func (m Mac) RunShortcut(ctx context.Context, name string) error {
	_, err := m.Run.Run(ctx, "shortcuts", "run", name)
	return err
}

func (m Mac) Shortcuts(ctx context.Context) ([]string, error) {
	out, err := m.Run.Run(ctx, "shortcuts", "list")
	if err != nil {
		return nil, err
	}
	return lines(out), nil
}

func (m Mac) Processes(ctx context.Context) ([]string, error) {
	out, err := m.Run.Run(ctx, "ps", "-axo", "comm=")
	if err != nil {
		return nil, err
	}
	return lines(out), nil
}

func lines(out []byte) []string {
	var res []string
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			res = append(res, l)
		}
	}
	return res
}
