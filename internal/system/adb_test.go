package system

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseADBDevices(t *testing.T) {
	out := `List of devices attached
29031FDH2005XL         device usb:1-1 product:panther model:Pixel_7 device:panther transport_id:3
192.168.1.23:5555      device product:a54x model:SM_A546E device:a54x transport_id:4
adb-R5CT-abc._adb-tls-connect._tcp device product:x model:Tab_S9 device:gts9 transport_id:5
emulator-5554          offline transport_id:6
ZY22BADC               unauthorized usb:1-2 transport_id:7
* daemon started successfully
adb server version (41) doesn't match this client (40); killing...
`
	got := ParseADBDevices([]byte(out))
	if len(got) != 5 {
		t.Fatalf("got %d devices: %+v", len(got), got)
	}
	if d := got[0]; d.Serial != "29031FDH2005XL" || d.State != "device" || d.Model != "Pixel 7" || d.WiFi || d.IP != "" {
		t.Fatalf("usb device = %+v", d)
	}
	if d := got[1]; !d.WiFi || d.IP != "192.168.1.23" || d.Model != "SM A546E" {
		t.Fatalf("wifi device = %+v", d)
	}
	if d := got[2]; !d.WiFi || d.IP != "" || d.Model != "Tab S9" {
		t.Fatalf("mdns device = %+v", d)
	}
	if got[3].State != "offline" || got[4].State != "unauthorized" {
		t.Fatalf("states = %q %q", got[3].State, got[4].State)
	}
	if len(ParseADBDevices([]byte("List of devices attached\n\n"))) != 0 {
		t.Fatal("empty list should parse to no devices")
	}
}

func TestADBActionsRejectUnknownSerial(t *testing.T) {
	a := NewADB(nil, "/nonexistent/adb", "/nonexistent/scrcpy", "", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := a.Mirror("--help"); err != ErrUnknownDevice {
		t.Fatalf("mirror err = %v", err)
	}
	if err := a.Reconnect(context.Background(), "x"); err != ErrUnknownDevice {
		t.Fatalf("reconnect err = %v", err)
	}
	a.Refresh(context.Background())
	if s := a.Snapshot(); s.Error != "not_installed" || s.CanMirror || len(s.Devices) != 0 {
		t.Fatalf("snapshot without adb = %+v", s)
	}
}

type recordRunner struct {
	out   string
	calls [][]string
}

func (r *recordRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, append([]string{name}, args...))
	return []byte(r.out), nil
}

func closedAddr(t *testing.T) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	return addr
}

func TestLogcatOpensAndroidStudio(t *testing.T) {
	run := &recordRunner{}
	a := NewADB(run, "/sdk/adb", "/nonexistent/scrcpy", "", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := a.Logcat(context.Background(), "x"); err != ErrUnknownDevice || len(run.calls) != 0 {
		t.Fatalf("unknown serial err = %v, calls = %q", err, run.calls)
	}
	a.snap.Devices = []AndroidDevice{{Serial: "10.0.0.5:5555", State: "device"}}
	if err := a.Logcat(context.Background(), "10.0.0.5:5555"); err != nil {
		t.Fatal(err)
	}
	if len(run.calls) != 1 || strings.Join(run.calls[0], " ") != "open -b com.google.android.studio" {
		t.Fatalf("calls = %q", run.calls)
	}
}

func TestStartServerOpensTerminalScript(t *testing.T) {
	run := &recordRunner{}
	a := NewADB(run, "/sdk/adb", "/nonexistent/scrcpy", "", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := a.StartServer(context.Background()); err != nil {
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
	if want := "#!/bin/sh\nrm -f \"$0\"\nexec '/sdk/adb' 'start-server'\n"; string(data) != want {
		t.Fatalf("script = %q", data)
	}
}

func TestConnect(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	run := &recordRunner{out: "connected to 10.0.0.5:5555\n"}
	a := NewADB(run, "/nonexistent/adb", "/nonexistent/scrcpy", "", slog.New(slog.NewTextHandler(io.Discard, nil)))
	a.server = ln.Addr().String()
	ctx := context.Background()

	for _, bad := range []struct {
		ip   string
		port int
	}{{"", 5555}, {"-h", 5555}, {"pixel.local", 5555}, {"10.0.0.5", 70000}, {"10.0.0.5", -1}} {
		if err := a.Connect(ctx, bad.ip, bad.port); err != ErrInvalidAddress {
			t.Fatalf("Connect(%q, %d) err = %v", bad.ip, bad.port, err)
		}
	}
	if err := a.Connect(ctx, "10.0.0.5", 0); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(run.calls[0], " "); got != "/nonexistent/adb connect 10.0.0.5:5555" {
		t.Fatalf("call = %q", got)
	}
	run.out = "already connected to 10.0.0.5:5555\n"
	if err := a.Connect(ctx, "10.0.0.5", 5555); err != nil {
		t.Fatalf("already connected should succeed: %v", err)
	}
	run.out = "failed to connect to '10.0.0.6:5555': Connection refused\n"
	var ce ConnectError
	if err := a.Connect(ctx, "10.0.0.6", 5555); !errors.As(err, &ce) || string(ce) != "failed to connect to '10.0.0.6:5555': Connection refused" {
		t.Fatalf("refused err = %v", err)
	}
	run.out = "connected to [fe80::1]:5555\n"
	if err := a.Connect(ctx, "fe80::1", 5555); err != nil || run.calls[len(run.calls)-1][2] != "[fe80::1]:5555" {
		t.Fatalf("ipv6 connect: %v %q", err, run.calls[len(run.calls)-1])
	}

	a.server = closedAddr(t)
	calls := len(run.calls)
	if err := a.Connect(ctx, "10.0.0.5", 5555); err != ErrServerDown || len(run.calls) != calls {
		t.Fatalf("server down: err = %v, calls %d -> %d", err, calls, len(run.calls))
	}
}

func TestRefreshDoesNotStartServer(t *testing.T) {
	fake := filepath.Join(t.TempDir(), "adb")
	if err := os.WriteFile(fake, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	run := &recordRunner{}
	a := NewADB(run, fake, "/nonexistent/scrcpy", "", slog.New(slog.NewTextHandler(io.Discard, nil)))
	a.server = closedAddr(t)
	a.Refresh(context.Background())
	if s := a.Snapshot(); s.Error != "server_down" || len(run.calls) != 0 {
		t.Fatalf("snapshot = %+v, calls = %q", s, run.calls)
	}
}

func TestActionsNeedRunningServer(t *testing.T) {
	run := &recordRunner{}
	a := NewADB(run, "/nonexistent/adb", "/nonexistent/scrcpy", "", slog.New(slog.NewTextHandler(io.Discard, nil)))
	a.server = closedAddr(t)
	a.snap.Devices = []AndroidDevice{{Serial: "10.0.0.5:5555", State: "device"}}
	if err := a.Reconnect(context.Background(), "10.0.0.5:5555"); err != ErrServerDown {
		t.Fatalf("reconnect err = %v", err)
	}
	if err := a.Mirror("10.0.0.5:5555"); err != ErrServerDown {
		t.Fatalf("mirror err = %v", err)
	}
	if len(run.calls) != 0 {
		t.Fatalf("adb ran with the server down: %q", run.calls)
	}
}

func TestInstallAPKOpensScriptInItsFolder(t *testing.T) {
	run := &recordRunner{}
	a := NewADB(run, "/sdk/adb", "/nonexistent/scrcpy", "", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := a.InstallAPK(context.Background(), "", 0); err != ErrNoInstallScript || len(run.calls) != 0 {
		t.Fatalf("unset script err = %v, calls = %q", err, run.calls)
	}
	dir := filepath.Join(t.TempDir(), "Shell IPTV")
	script := filepath.Join(dir, "aptashell_IPTV.sh")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("#!/bin/bash\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	a = NewADB(run, "/sdk/adb", "/nonexistent/scrcpy", script, slog.New(slog.NewTextHandler(io.Discard, nil)))
	a.Refresh(context.Background())
	if !a.Snapshot().CanInstall {
		t.Fatal("snapshot should report canInstall")
	}
	if err := a.InstallAPK(context.Background(), "10.0.0.5; rm -rf ~", 5555); err != ErrInvalidAddress || len(run.calls) != 0 {
		t.Fatalf("bad ip err = %v, calls = %q", err, run.calls)
	}
	for i, tc := range []struct {
		ip   string
		port int
		args string
	}{
		{"", 5555, ""},
		{"10.0.0.5", 0, " '10.0.0.5:5555'"},
		{"10.0.0.5", 5556, " '10.0.0.5:5556'"},
	} {
		if err := a.InstallAPK(context.Background(), tc.ip, tc.port); err != nil {
			t.Fatal(err)
		}
		if len(run.calls) != i+1 || strings.Join(run.calls[i][:3], " ") != "open -a Terminal" {
			t.Fatalf("calls = %q", run.calls)
		}
		command := run.calls[i][3]
		t.Cleanup(func() { os.Remove(command) })
		data, _ := os.ReadFile(command)
		if want := "cd '" + dir + "' || exit 1\nexec '" + script + "'" + tc.args + "\n"; !strings.HasSuffix(string(data), want) {
			t.Fatalf("script = %q, want suffix %q", data, want)
		}
	}
}
