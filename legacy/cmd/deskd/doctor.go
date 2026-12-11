package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"desk/internal/system"
)

func doctor() error {
	e, err := setup()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return runDoctor(ctx, os.Stdout, e)
}

func runDoctor(ctx context.Context, w io.Writer, e env) error {
	ok := func(label, detail string) { fmt.Fprintf(w, "  ok       %-22s %s\n", label, detail) }
	bad := func(label, detail string) { fmt.Fprintf(w, "  MISSING  %-22s %s\n", label, detail) }
	check := func(label, path string) {
		if _, err := os.Stat(path); err != nil {
			bad(label, path)
			return
		}
		ok(label, path)
	}

	fmt.Fprintf(w, "config: %s\n\napps\n", filepath.Join(e.dir, "config.json"))
	for _, a := range e.cfg.Apps {
		check(a.Name, a.Path)
	}
	fmt.Fprintln(w, "\nfolders")
	for _, f := range e.cfg.Folders {
		check(f.Name, f.Path)
	}
	fmt.Fprintln(w, "\npaths")
	check("projects root", e.cfg.ProjectsRoot)
	check("editor", e.cfg.EditorApp)
	check("adb", e.cfg.AdbPath)
	check("scrcpy", e.cfg.ScrcpyPath)
	if e.cfg.ApkInstallScript != "" {
		check("apk install script", e.cfg.ApkInstallScript)
	}
	check("docker socket", e.cfg.DockerSocket)
	if _, err := os.Stat(e.cfg.TodayFile); err != nil {
		ok("today file", e.cfg.TodayFile+" (created on first use)")
	} else {
		ok("today file", e.cfg.TodayFile)
	}
	ok("done archive", e.cfg.DoneFile)

	fmt.Fprintln(w, "\nintegrations")
	switch net := system.NewNetwork(e.mac.Run, e.log).Detect(ctx); {
	case net.Kind == system.KindNone:
		bad("network", "no active Ethernet or Wi-Fi connection")
	case net.Online:
		ok("network", fmt.Sprintf("%s (%s, %s), online", net.Port, net.Device, net.IP))
	default:
		bad("network", fmt.Sprintf("%s (%s, %s), no internet", net.Port, net.Device, net.IP))
	}
	switch r, err := system.ReadBatteryReport(e.batteryFile()); {
	case err != nil:
		bad("bluetooth battery", "no report yet (run `make install`, then allow Desk Bluetooth in Privacy & Security > Bluetooth)")
	case !r.Fresh(time.Now()):
		bad("bluetooth battery", "stale since "+r.UpdatedAt.Local().Format("2006-01-02 15:04")+" (see ~/Library/Logs/desk-bt.log)")
	case len(r.Devices) == 0:
		ok("bluetooth battery", "helper running, no device reports battery")
	default:
		levels := make([]string, 0, len(r.Devices))
		for _, d := range r.Devices {
			levels = append(levels, fmt.Sprintf("%s %d%%", d.Name, d.Battery))
		}
		ok("bluetooth battery", strings.Join(levels, ", "))
	}
	g := e.google()
	check("google client", g.SecretPath)
	if _, err := os.Stat(g.Tokens.Path); err != nil {
		bad("google token", "run `deskd auth`")
	} else {
		ok("google token", g.Tokens.Path)
	}
	if shortcuts, err := e.mac.Shortcuts(ctx); err != nil {
		bad("shortcuts", err.Error())
	} else {
		for _, name := range []string{e.cfg.FocusOnShortcut, e.cfg.FocusOffShortcut} {
			if name == "" {
				continue
			}
			if slices.Contains(shortcuts, name) {
				ok("shortcut", name)
			} else {
				bad("shortcut", name+" (create it in the Shortcuts app)")
			}
		}
	}

	fmt.Fprintln(w, "\nserver")
	url := fmt.Sprintf("http://127.0.0.1:%d/healthz", e.cfg.Port)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("build health request: %w", err)
	}
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		bad("deskd", "not running on "+url+" (run `make install`)")
		return nil
	}
	resp.Body.Close()
	ok("deskd", fmt.Sprintf("running → add http://127.0.0.1:%d/ in Plash", e.cfg.Port))
	return nil
}
