package tests

import (
	"context"
	"strings"
	"sync"

	"go.laravel.com/laraveltest"

	"app/services"
)

// Runner records every command the app would run on macOS instead of running it.
type Runner struct {
	mu    sync.Mutex
	calls [][]string
}

func (r *Runner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, append([]string{name}, args...))
	if name == "ps" {
		return []byte("/Applications/Visual Studio Code.app/Contents/MacOS/Electron\n"), nil
	}
	return nil, nil
}

// Opened returns the arguments of every `open` call, in order.
func (r *Runner) Opened() []string { return r.Calls("open") }

// Calls returns the arguments of every call to the named command, in order.
func (r *Runner) Calls(name string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, c := range r.calls {
		if c[0] == name {
			out = append(out, strings.Join(c[1:], " "))
		}
	}
	return out
}

func (r *Runner) All() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.calls))
	for i, c := range r.calls {
		out[i] = strings.Join(c, " ")
	}
	return out
}

// FakeMac makes the client's app record macOS commands instead of running them.
func FakeMac(client *laraveltest.Client) *Runner {
	r := &Runner{}
	services.From(client.Context()).Mac.Run = r
	return r
}
