package system

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"app/internal/execx"
	"app/internal/macos"
)

var (
	ErrUnknownDevice   = errors.New("unknown android device")
	ErrNotInstalled    = errors.New("not installed")
	ErrServerDown      = errors.New("adb server not running")
	ErrInvalidAddress  = errors.New("invalid device address")
	ErrNoInstallScript = errors.New("apk install script not found")
)

type ConnectError string

func (e ConnectError) Error() string { return string(e) }

type AndroidDevice struct {
	Serial string `json:"serial"`
	State  string `json:"state"`
	Model  string `json:"model,omitempty"`
	WiFi   bool   `json:"wifi"`
	IP     string `json:"ip,omitempty"`
}

type ADBSnapshot struct {
	Devices    []AndroidDevice `json:"devices"`
	CanMirror  bool            `json:"canMirror"`
	CanInstall bool            `json:"canInstall"`
	Error      string          `json:"error,omitempty"`
}

type ADB struct {
	run     execx.Runner
	adb     string
	scrcpy  string
	install string
	server  string
	log     *slog.Logger

	mu        sync.RWMutex
	snap      ADBSnapshot
	mirroring map[string]bool
}

func NewADB(run execx.Runner, adbPath, scrcpyPath, installScript string, log *slog.Logger) *ADB {
	return &ADB{run: run, adb: adbPath, scrcpy: scrcpyPath, install: installScript, server: "127.0.0.1:5037", log: log, snap: ADBSnapshot{Devices: []AndroidDevice{}}, mirroring: map[string]bool{}}
}

func (a *ADB) Snapshot() ADBSnapshot {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.snap
}

func (a *ADB) Refresh(ctx context.Context) {
	snap := ADBSnapshot{Devices: []AndroidDevice{}, CanMirror: fileExists(a.scrcpy), CanInstall: a.install != "" && fileExists(a.install)}
	var runErr error
	if !fileExists(a.adb) {
		snap.Error = "not_installed"
	} else if !a.serverUp() {
		snap.Error = "server_down"
	} else if out, err := a.run.Run(ctx, a.adb, "devices", "-l"); err != nil {
		snap.Error, runErr = "unavailable", err
	} else {
		snap.Devices = ParseADBDevices(out)
	}

	a.mu.Lock()
	prev := a.snap
	a.snap = snap
	a.mu.Unlock()

	if snap.Error != prev.Error && snap.Error != "" {
		a.log.Warn("adb unavailable", "state", snap.Error, "path", a.adb, "err", runErr)
	}
	if len(snap.Devices) != len(prev.Devices) {
		a.log.Info("android devices changed", "count", len(snap.Devices))
	}
}

// NOTE: deskd never lets adb start its server: macOS denies Local Network access to a server spawned
// by this launchd agent, so Wi-Fi devices fail with "No route to host". StartServer runs it from Terminal.
func (a *ADB) serverUp() bool {
	c, err := net.DialTimeout("tcp", a.server, 300*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// NOTE: the script installs everything in its own apk/ folder, so it runs interactively in Terminal
// from its directory; it also kills the adb server when done. With no ip it asks for the device IPs itself.
func (a *ADB) InstallAPK(ctx context.Context, ip string, port int) error {
	if a.install == "" || !fileExists(a.install) {
		return ErrNoInstallScript
	}
	args := []string{a.install}
	if ip != "" {
		addr, err := deviceAddr(ip, port)
		if err != nil {
			return err
		}
		args = append(args, addr)
	}
	if err := (macos.Mac{Run: a.run}).TerminalIn(ctx, filepath.Dir(a.install), args...); err != nil {
		return fmt.Errorf("open apk installer: %w", err)
	}
	a.log.Info("apk installer opened", "script", a.install, "addr", strings.Join(args[1:], " "))
	return nil
}

func deviceAddr(ip string, port int) (string, error) {
	if port == 0 {
		port = 5555
	}
	if net.ParseIP(ip) == nil || port < 1 || port > 65535 {
		return "", ErrInvalidAddress
	}
	return net.JoinHostPort(ip, strconv.Itoa(port)), nil
}

func (a *ADB) StartServer(ctx context.Context) error {
	if err := (macos.Mac{Run: a.run}).Terminal(ctx, a.adb, "start-server"); err != nil {
		return fmt.Errorf("start adb server: %w", err)
	}
	a.log.Info("adb server start requested")
	return nil
}

// NOTE: adb connect exits 0 even when it fails, so the result is read from its output, and an
// unreachable IP would block for ~75s without the timeout.
func (a *ADB) Connect(ctx context.Context, ip string, port int) error {
	addr, err := deviceAddr(ip, port)
	if err != nil {
		return err
	}
	if !a.serverUp() {
		return ErrServerDown
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := a.run.Run(cctx, a.adb, "connect", addr)
	if cctx.Err() != nil {
		return ConnectError("tidak ada respons dari " + addr)
	}
	if err != nil {
		return fmt.Errorf("adb connect: %w", err)
	}
	msg := strings.TrimSpace(string(out))
	if !strings.HasPrefix(msg, "connected to") && !strings.HasPrefix(msg, "already connected to") {
		a.log.Info("adb connect failed", "addr", addr, "result", msg)
		return ConnectError(msg)
	}
	a.log.Info("adb connect", "addr", addr, "result", msg)
	a.Refresh(ctx)
	return nil
}

func (a *ADB) known(serial string) bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, d := range a.snap.Devices {
		if d.Serial == serial {
			return true
		}
	}
	return false
}

func (a *ADB) Reconnect(ctx context.Context, serial string) error {
	if !a.known(serial) {
		return ErrUnknownDevice
	}
	if !a.serverUp() {
		return ErrServerDown
	}
	if _, err := a.run.Run(ctx, a.adb, "-s", serial, "reconnect"); err != nil {
		return fmt.Errorf("adb reconnect: %w", err)
	}
	a.log.Info("adb reconnect", "serial", serial)
	a.Refresh(ctx)
	return nil
}

// NOTE: scrcpy runs in its own process group so it outlives deskd restarts, and gets ADB=<adbPath>
// so it talks to the same adb server as deskd and Android Studio instead of Homebrew's build.
func (a *ADB) Mirror(serial string) error {
	if !a.known(serial) {
		return ErrUnknownDevice
	}
	if !a.serverUp() {
		return ErrServerDown
	}
	if !fileExists(a.scrcpy) {
		return ErrNotInstalled
	}
	a.mu.Lock()
	if a.mirroring[serial] {
		a.mu.Unlock()
		return nil
	}
	a.mirroring[serial] = true
	a.mu.Unlock()

	cmd := exec.Command(a.scrcpy, "-s", serial)
	cmd.Env = append(os.Environ(), "ADB="+a.adb)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		a.mu.Lock()
		delete(a.mirroring, serial)
		a.mu.Unlock()
		return fmt.Errorf("start scrcpy: %w", err)
	}
	a.log.Info("mirror started", "serial", serial, "pid", cmd.Process.Pid)
	go func() {
		err := cmd.Wait()
		a.mu.Lock()
		delete(a.mirroring, serial)
		a.mu.Unlock()
		a.log.Info("mirror ended", "serial", serial, "err", err)
	}()
	return nil
}

func (a *ADB) Logcat(ctx context.Context, serial string) error {
	if !a.known(serial) {
		return ErrUnknownDevice
	}
	if _, err := a.run.Run(ctx, "open", "-b", "com.google.android.studio"); err != nil {
		return fmt.Errorf("open android studio: %w", err)
	}
	a.log.Info("logcat opened", "serial", serial)
	return nil
}

var adbStates = map[string]bool{
	"device": true, "offline": true, "unauthorized": true, "authorizing": true, "connecting": true,
	"bootloader": true, "recovery": true, "sideload": true, "rescue": true, "host": true, "detached": true,
}

func ParseADBDevices(out []byte) []AndroidDevice {
	devices := []AndroidDevice{}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || !adbStates[f[1]] {
			continue
		}
		d := AndroidDevice{Serial: f[0], State: f[1]}
		for _, kv := range f[2:] {
			if v, ok := strings.CutPrefix(kv, "model:"); ok {
				d.Model = strings.ReplaceAll(v, "_", " ")
			}
		}
		if host, _, err := net.SplitHostPort(d.Serial); err == nil && net.ParseIP(host) != nil {
			d.WiFi, d.IP = true, host
		} else if strings.Contains(d.Serial, "._adb-tls-connect._tcp") {
			d.WiFi = true
		}
		devices = append(devices, d)
	}
	return devices
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
