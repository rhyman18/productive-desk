package macos

import (
	"context"
	"os"
	"strings"

	"desk/internal/execx"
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

// NOTE: commands open in Terminal through a throwaway .command file instead of AppleScript, so no
// Automation permission is needed; the script deletes itself as soon as Terminal runs it.
func (m Mac) Terminal(ctx context.Context, args ...string) error {
	return m.TerminalIn(ctx, "", args...)
}

// TerminalIn is Terminal started from dir, for scripts that use paths relative to their own folder.
func (m Mac) TerminalIn(ctx context.Context, dir string, args ...string) error {
	f, err := os.CreateTemp("", "desk-*.command")
	if err != nil {
		return err
	}
	_, err = f.WriteString(terminalScript(dir, args))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(f.Name(), 0o700)
	}
	if err == nil {
		_, err = m.Run.Run(ctx, "open", "-a", "Terminal", f.Name())
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

func terminalScript(dir string, args []string) string {
	quoted := make([]string, len(args))
	for i, s := range args {
		quoted[i] = shellQuote(s)
	}
	cd := ""
	if dir != "" {
		cd = "cd " + shellQuote(dir) + " || exit 1\n"
	}
	return "#!/bin/sh\nrm -f \"$0\"\n" + cd + "exec " + strings.Join(quoted, " ") + "\n"
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
