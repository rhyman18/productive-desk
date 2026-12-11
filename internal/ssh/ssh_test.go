package ssh

import (
	"context"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"

	"app/internal/macos"
)

type recordRunner struct{ calls [][]string }

func (r *recordRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, append([]string{name}, args...))
	return nil, nil
}

type memStore struct {
	hosts []Host
	saves int
}

func (m *memStore) Load(context.Context) ([]Host, error) { return slices.Clone(m.hosts), nil }

func (m *memStore) Save(_ context.Context, hosts []Host) error {
	m.hosts, m.saves = slices.Clone(hosts), m.saves+1
	return nil
}

func newService(t *testing.T) (*Service, *recordRunner, *memStore) {
	run := &recordRunner{}
	store := &memStore{}
	return New(store, macos.Mac{Run: run}, slog.New(slog.NewTextHandler(io.Discard, nil))), run, store
}

func script(t *testing.T, call []string) string {
	t.Helper()
	if len(call) != 4 || strings.Join(call[:3], " ") != "open -a Terminal" {
		t.Fatalf("call = %q", call)
	}
	t.Cleanup(func() { os.Remove(call[3]) })
	data, err := os.ReadFile(call[3])
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestConnectRejectsInvalidInput(t *testing.T) {
	s, run, store := newService(t)
	for _, h := range []Host{
		{User: "-oProxyCommand=x", Host: "10.0.0.5"},
		{User: "deploy", Host: "-x"},
		{User: "deploy", Host: "a b"},
		{User: "deploy", Host: "10.0.0.5", Port: 70000},
		{User: "", Host: "10.0.0.5"},
	} {
		if _, err := s.Connect(context.Background(), h); err != ErrInvalid {
			t.Fatalf("Connect(%+v) err = %v", h, err)
		}
	}
	if store.saves != 0 || len(run.calls) != 0 {
		t.Fatalf("invalid input saved %d times or ran %q", store.saves, run.calls)
	}
}

func TestConnectSavesOpensAndReuses(t *testing.T) {
	s, run, _ := newService(t)
	ctx := context.Background()
	h, err := s.Connect(ctx, Host{User: "deploy", Host: "10.0.0.5"})
	if err != nil {
		t.Fatal(err)
	}
	if h.Port != 22 || h.User != "deploy" || len(h.ID) != 12 {
		t.Fatalf("host = %+v", h)
	}
	if got := script(t, run.calls[0]); got != "#!/bin/sh\nrm -f \"$0\"\nexec '/usr/bin/ssh' '-p' '22' '--' 'deploy@10.0.0.5'\n" {
		t.Fatalf("script = %q", got)
	}

	again, err := s.Connect(ctx, Host{User: "deploy", Host: "10.0.0.5", Port: 22})
	if err != nil || again.ID != h.ID {
		t.Fatalf("reuse = %+v, %v", again, err)
	}
	script(t, run.calls[1])
	if _, err := s.Connect(ctx, Host{User: "pi", Host: "raspberrypi.local", Port: 2222}); err != nil {
		t.Fatal(err)
	}
	script(t, run.calls[2])
	if _, err := s.Connect(ctx, Host{User: "root", Host: "fe80::1"}); err != nil {
		t.Fatal(err)
	}
	script(t, run.calls[3])

	list, err := s.List(ctx)
	if err != nil || len(list) != 3 || list[0].ID != h.ID {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if err := s.Open(ctx, list[1].ID); err != nil {
		t.Fatal(err)
	}
	if got := script(t, run.calls[4]); !strings.Contains(got, "'-p' '2222' '--' 'pi@raspberrypi.local'") {
		t.Fatalf("open script = %q", got)
	}
	if err := s.Remove(ctx, list[0].ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.List(ctx); len(list) != 2 {
		t.Fatalf("after remove = %+v", list)
	}
	if err := s.Remove(ctx, "aaaaaaaaaaaa"); err != ErrNotFound {
		t.Fatalf("remove unknown = %v", err)
	}
	if err := s.Open(ctx, "aaaaaaaaaaaa"); err != ErrNotFound {
		t.Fatalf("open unknown = %v", err)
	}
}

func TestOpenRevalidatesStoredHost(t *testing.T) {
	s, run, store := newService(t)
	store.hosts = []Host{{ID: "abcdefabcdef", User: "-oProxyCommand=evil", Host: "10.0.0.5", Port: 22}}
	if err := s.Open(context.Background(), "abcdefabcdef"); err != ErrInvalid || len(run.calls) != 0 {
		t.Fatalf("err = %v, calls = %q", err, run.calls)
	}
}
