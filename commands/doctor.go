package commands

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/model"

	"app/internal/bitbucket"
	"app/internal/system"
	"app/models"
	"app/services"
)

// Doctor checks the config paths, integrations and the running server.
type Doctor struct{}

func (*Doctor) Name() string        { return "doctor" }
func (*Doctor) Description() string { return "Check deskd's config, integrations and server" }

func (*Doctor) Run(ctx context.Context, c *console.Console) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	s := services.From(ctx)
	ok := func(label, detail string) { c.Linef("  ok       %-22s %s", label, detail) }
	bad := func(label, detail string) { c.Linef("  MISSING  %-22s %s", label, detail) }
	check := func(label, path string) {
		if _, err := os.Stat(path); err != nil {
			bad(label, path)
			return
		}
		ok(label, path)
	}

	c.Linef("config: %s", filepath.Join(s.Dir, "config.json"))
	c.Line("\napps")
	for _, a := range s.Cfg.Apps {
		check(a.Name, a.Path)
	}
	c.Line("\nfolders")
	for _, f := range s.Cfg.Folders {
		check(f.Name, f.Path)
	}
	c.Line("\npaths")
	check("projects root", s.Cfg.ProjectsRoot)
	check("editor", s.Cfg.EditorApp)
	check("docker socket", s.Cfg.DockerSocket)
	if _, err := model.Query[models.TodayList]().Exists(ctx); err != nil {
		bad("database", "run `make migrate` in ~/Work/Codebase/desk ("+err.Error()+")")
	} else {
		ok("database", "migrated")
	}

	c.Line("\nintegrations")
	switch net := system.NewNetwork(s.Mac.Run, slog.Default()).Detect(ctx); {
	case net.Kind == system.KindNone:
		bad("network", "no active Ethernet or Wi-Fi connection")
	case net.Online:
		ok("network", fmt.Sprintf("%s (%s, %s), online", net.Port, net.Device, net.IP))
	default:
		bad("network", fmt.Sprintf("%s (%s, %s), no internet", net.Port, net.Device, net.IP))
	}
	switch r, err := system.ReadBatteryReport(filepath.Join(s.Dir, "bt-battery.json")); {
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
	check("google client", s.Google.SecretPath)
	if _, err := s.Google.Tokens.Load(ctx); err != nil {
		bad("google token", "run `make auth` in ~/Work/Codebase/desk")
	} else {
		ok("google token", "stored in the database")
	}
	bitbucketPath := filepath.Join(s.Dir, "bitbucket.json")
	if settings, err := bitbucket.LoadSettings(bitbucketPath); errors.Is(err, bitbucket.ErrNotConfigured) {
		bad("bitbucket", bitbucketPath+" (see Bitbucket in README.md)")
	} else if err != nil {
		bad("bitbucket", err.Error())
	} else if info, err := os.Stat(bitbucketPath); err != nil || info.Mode().Perm()&0o077 != 0 {
		bad("bitbucket", "other users can read the token, run `chmod 600 "+bitbucketPath+"`")
	} else {
		ok("bitbucket", fmt.Sprintf("token set, watching %d repos for reviews", len(settings.Repos)))
	}
	switch st, err := s.Claude.Read(); {
	case err != nil:
		bad("claude data", err.Error())
	case st.LimitsAt == nil || st.TasksAt == nil:
		bad("claude data", "not complete yet (see Claude in README.md)")
	case st.Stale:
		bad("claude data", "stale, check the scheduled task in the Claude app")
	default:
		ok("claude data", fmt.Sprintf("%d limits, %d tasks", len(st.Limits), len(st.Tasks)))
	}
	if shortcuts, err := s.Mac.Shortcuts(ctx); err != nil {
		bad("shortcuts", err.Error())
	} else {
		for _, name := range []string{s.Cfg.FocusOnShortcut, s.Cfg.FocusOffShortcut} {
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

	c.Line("\nserver")
	port := config.From(ctx).Server.Port
	url := fmt.Sprintf("http://127.0.0.1:%d/up", port)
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
	if resp.StatusCode != http.StatusOK {
		bad("deskd", fmt.Sprintf("%s answered %d, is another program on port %d?", url, resp.StatusCode, port))
		return nil
	}
	ok("deskd", fmt.Sprintf("running → add http://127.0.0.1:%d/ in Plash", port))
	return nil
}
