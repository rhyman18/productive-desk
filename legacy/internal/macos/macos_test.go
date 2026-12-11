package macos

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
)

type recordRunner struct{ calls [][]string }

func (r *recordRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, append([]string{name}, args...))
	return nil, nil
}

func TestShellQuoteRoundTrip(t *testing.T) {
	for _, s := range []string{"192.168.1.23:5555", "a'b; rm -rf ~", `$(id) "x" \n`, ""} {
		out, err := exec.Command("/bin/sh", "-c", "printf %s "+shellQuote(s)).Output()
		if err != nil || string(out) != s {
			t.Fatalf("quote %q -> %q (%v)", s, out, err)
		}
	}
}

func TestTerminalWritesSelfDeletingScript(t *testing.T) {
	run := &recordRunner{}
	if err := (Mac{Run: run}).Terminal(context.Background(), "/usr/bin/ssh", "-p", "22", "--", "a'b@host"); err != nil {
		t.Fatal(err)
	}
	if len(run.calls) != 1 || len(run.calls[0]) != 4 || strings.Join(run.calls[0][:3], " ") != "open -a Terminal" {
		t.Fatalf("calls = %q", run.calls)
	}
	path := run.calls[0][3]
	t.Cleanup(func() { os.Remove(path) })
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o700 || !strings.HasSuffix(path, ".command") {
		t.Fatalf("script %s: %v %v", path, fi, err)
	}
	data, _ := os.ReadFile(path)
	if want := "#!/bin/sh\nrm -f \"$0\"\nexec '/usr/bin/ssh' '-p' '22' '--' 'a'\\''b@host'\n"; string(data) != want {
		t.Fatalf("script = %q", data)
	}
}

func TestTerminalInChangesDirectory(t *testing.T) {
	run := &recordRunner{}
	if err := (Mac{Run: run}).TerminalIn(context.Background(), "/Users/me/Work/Apk/Shell IPTV", "/Users/me/Work/Apk/Shell IPTV/aptashell.sh"); err != nil {
		t.Fatal(err)
	}
	path := run.calls[0][3]
	t.Cleanup(func() { os.Remove(path) })
	data, _ := os.ReadFile(path)
	if want := "#!/bin/sh\nrm -f \"$0\"\ncd '/Users/me/Work/Apk/Shell IPTV' || exit 1\nexec '/Users/me/Work/Apk/Shell IPTV/aptashell.sh'\n"; string(data) != want {
		t.Fatalf("script = %q", data)
	}
}
