package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"desk/internal/apps"
	"desk/internal/calendar"
	"desk/internal/config"
	"desk/internal/dashboard"
	"desk/internal/macos"
	"desk/internal/pomodoro"
	"desk/internal/projects"
	"desk/internal/scratch"
	"desk/internal/ssh"
	"desk/internal/system"
	"desk/internal/today"
)

const (
	testToken = "0123456789abcdef0123456789abcdef"
	testPort  = 7777
	testHost  = "127.0.0.1:7777"
)

type fakeLauncher struct{ opened [][]string }

func (f *fakeLauncher) Open(_ context.Context, args ...string) error {
	f.opened = append(f.opened, args)
	return nil
}

func (f *fakeLauncher) Processes(context.Context) ([]string, error) {
	return []string{"/Applications/Visual Studio Code.app/Contents/MacOS/Electron"}, nil
}

type nopHooks struct{}

func (nopHooks) FocusStarted(time.Time) {}
func (nopHooks) FocusStopped()          {}
func (nopHooks) Notify(string, string)  {}

type memStore struct{ st *pomodoro.State }

func (m *memStore) Load() (pomodoro.State, error) {
	if m.st == nil {
		return pomodoro.State{}, os.ErrNotExist
	}
	return *m.st, nil
}

func (m *memStore) Save(s pomodoro.State) error { m.st = &s; return nil }

type emptySource struct{}

func (emptySource) Events(context.Context, string, time.Time, time.Time) ([]calendar.Event, error) {
	return nil, nil
}

type fakeWriter struct{ err error }

func (f *fakeWriter) CanWrite() bool { return f.err == nil }
func (f *fakeWriter) CreateEvent(_ context.Context, _ string, w calendar.EventWrite) (calendar.Event, error) {
	return calendar.Event{ID: "evt1", Title: w.Title, Start: w.Start, End: w.End, Editable: true}, f.err
}
func (f *fakeWriter) UpdateEvent(_ context.Context, _, id string, w calendar.EventWrite) (calendar.Event, error) {
	return calendar.Event{ID: id, Title: w.Title}, f.err
}
func (f *fakeWriter) DeleteEvent(context.Context, string, string) error { return f.err }

var writer = &fakeWriter{}

// terminalRunner stands in for `open -a Terminal <script>` and removes the script it was given.
type terminalRunner struct{ t *testing.T }

func (r terminalRunner) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	if n := len(args); n > 0 {
		r.t.Cleanup(func() { os.Remove(args[n-1]) })
	}
	return nil, nil
}

func newTestServer(t *testing.T) (http.Handler, *fakeLauncher) {
	t.Helper()
	writer.err = nil
	dir := t.TempDir()
	root := filepath.Join(dir, "Codebase")
	os.MkdirAll(filepath.Join(root, "api-go"), 0o755)
	os.WriteFile(filepath.Join(root, "api-go", "go.mod"), []byte("module x"), 0o644)
	todayPath := filepath.Join(dir, "today.md")
	os.WriteFile(todayPath, []byte("- [ ] First task\n"), 0o600)
	donePath := filepath.Join(dir, "done.md")
	os.WriteFile(donePath, []byte("# Done\n"), 0o600)

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Default()
	cfg.EditorApp = "/Applications/Visual Studio Code.app"
	launcher := &fakeLauncher{}
	appsSvc := apps.New(cfg, launcher, log)
	pomo := pomodoro.New(&memStore{}, nopHooks{}, log, time.Now)
	projectsSvc := projects.New(root, 5, nil, appsSvc)
	todaySvc := today.New(todayPath, donePath, "", appsSvc, log)
	adb := system.NewADB(nil, filepath.Join(dir, "adb"), filepath.Join(dir, "scrcpy"), "", log)
	sshSvc := ssh.New(ssh.FileStore{Path: filepath.Join(dir, "ssh.json")}, macos.Mac{Run: terminalRunner{t}}, log)
	h, err := New(Deps{
		Dashboard: &dashboard.Service{
			Pomodoro:  pomo,
			Apps:      appsSvc,
			Projects:  projectsSvc,
			Today:     todaySvc,
			Bluetooth: system.NewBluetooth(nil, "", log),
			Network:   system.NewNetwork(nil, log),
			ADB:       adb,
			Ports:     system.NewPorts(nil, []config.Service{{Name: "MySQL", Port: 3306}}, "", log),
			SSH:       sshSvc,
			Log:       log,
			Now:       time.Now,
		},
		Pomodoro: pomo,
		Apps:     appsSvc,
		Projects: projectsSvc,
		Today:    todaySvc,
		Calendar: calendar.NewService(emptySource{}, writer, "primary", "", time.Minute, time.Now, log),
		ADB:      adb,
		Scratch:  scratch.New(filepath.Join(dir, "scratchpad.md"), log),
		SSH:      sshSvc,
		Web: fstest.MapFS{
			"index.html":        {Data: []byte(`<meta name="desk-token" content="{{TOKEN}}">`)},
			"assets/styles.css": {Data: []byte("body{}")},
		},
		Token: testToken,
		Port:  testPort,
		Log:   log,
		Now:   time.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	return h, launcher
}

func do(h http.Handler, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = testHost
	for k, v := range headers {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

var auth = map[string]string{"X-Desk-Token": testToken}

func with(extra map[string]string) map[string]string {
	m := map[string]string{"X-Desk-Token": testToken}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func TestIndexInjectsTokenAndSetsCSP(t *testing.T) {
	h, _ := newTestServer(t)
	rec := do(h, "GET", "/", "", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), testToken) {
		t.Fatalf("index: %d %q", rec.Code, rec.Body.String())
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") {
		t.Fatalf("missing CSP: %q", csp)
	}
	if rec := do(h, "GET", "/assets/styles.css", "", nil); rec.Code != 200 {
		t.Fatalf("asset status %d", rec.Code)
	}
}

func TestGuards(t *testing.T) {
	h, launcher := newTestServer(t)
	cases := []struct {
		name    string
		method  string
		path    string
		headers map[string]string
		want    int
	}{
		{"rebinding host", "GET", "/", map[string]string{"Host": "evil.example:7777"}, http.StatusForbidden},
		{"missing token", "GET", "/api/state", nil, http.StatusUnauthorized},
		{"wrong token", "GET", "/api/state", map[string]string{"X-Desk-Token": "nope"}, http.StatusUnauthorized},
		{"foreign origin", "POST", "/api/open/app/vscode", with(map[string]string{"Origin": "https://evil.example"}), http.StatusForbidden},
		{"cross-site fetch", "POST", "/api/open/app/vscode", with(map[string]string{"Sec-Fetch-Site": "cross-site"}), http.StatusForbidden},
	}
	for _, c := range cases {
		if rec := do(h, c.method, c.path, "", c.headers); rec.Code != c.want {
			t.Errorf("%s: status %d, want %d", c.name, rec.Code, c.want)
		}
	}
	if len(launcher.opened) != 0 {
		t.Fatalf("rejected requests must not open anything: %v", launcher.opened)
	}
}

func TestStateAndActions(t *testing.T) {
	h, launcher := newTestServer(t)

	rec := do(h, "GET", "/api/state", "", auth)
	if rec.Code != 200 {
		t.Fatalf("state %d: %s", rec.Code, rec.Body)
	}
	var st struct {
		Pomodoro pomodoro.View      `json:"pomodoro"`
		Apps     []apps.App         `json:"apps"`
		Projects []projects.Project `json:"projects"`
		Today    *today.Today       `json:"today"`
	}
	json.Unmarshal(rec.Body.Bytes(), &st)
	if st.Pomodoro.Status != pomodoro.Idle || len(st.Projects) != 1 || st.Projects[0].Kind != "go" || st.Today == nil || len(st.Today.Tasks) != 1 {
		t.Fatalf("state = %+v", st)
	}
	for _, a := range st.Apps {
		if a.ID == "vscode" && !a.Running {
			t.Fatal("vscode should be detected as running")
		}
	}

	sameOrigin := with(map[string]string{"Origin": "http://127.0.0.1:7777", "Sec-Fetch-Site": "same-origin"})
	if rec := do(h, "POST", "/api/pomodoro/toggle", "", sameOrigin); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"status":"running"`) {
		t.Fatalf("toggle: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "POST", "/api/pomodoro/preset", `{"preset":9}`, sameOrigin); rec.Code != 400 {
		t.Fatalf("bad preset: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/pomodoro/explode", "", sameOrigin); rec.Code != 404 {
		t.Fatalf("unknown action: %d", rec.Code)
	}

	if rec := do(h, "POST", "/api/open/app/vscode", "", sameOrigin); rec.Code != 204 {
		t.Fatalf("open app: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/open/app/unknown", "", sameOrigin); rec.Code != 404 {
		t.Fatalf("unknown app: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/open/project/api-go", "", sameOrigin); rec.Code != 204 {
		t.Fatalf("open project: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/open/project/..%2F..%2Fetc", "", sameOrigin); rec.Code != 400 {
		t.Fatalf("traversal project: %d", rec.Code)
	}
	if len(launcher.opened) != 2 || launcher.opened[0][1] != "/Applications/Visual Studio Code.app" || !strings.HasSuffix(launcher.opened[1][2], "api-go") {
		t.Fatalf("opened = %v", launcher.opened)
	}
	if rec := do(h, "POST", "/api/open/done", "", sameOrigin); rec.Code != 204 || !strings.HasSuffix(launcher.opened[2][2], "done.md") {
		t.Fatalf("open done: %d %v", rec.Code, launcher.opened)
	}
	if rec := do(h, "POST", "/api/adb/--help/mirror", "", sameOrigin); rec.Code != 404 {
		t.Fatalf("unknown adb serial: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/adb/connect", `{"ip":"not-an-ip","port":5555}`, sameOrigin); rec.Code != 400 {
		t.Fatalf("adb connect bad ip: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/adb/connect", `{"ip":"10.0.0.5","port":5555,"x":1}`, sameOrigin); rec.Code != 400 {
		t.Fatalf("adb connect unknown field: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/adb/install", "", sameOrigin); rec.Code != 404 || !strings.Contains(rec.Body.String(), "apkInstallScript") {
		t.Fatalf("adb install without script: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "POST", "/api/adb/x/logcat", "", sameOrigin); rec.Code != 404 {
		t.Fatalf("logcat unknown serial: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/adb/x/reboot", "", sameOrigin); rec.Code != 404 {
		t.Fatalf("unknown adb action: %d", rec.Code)
	}

	rec = do(h, "PUT", "/api/scratch", `{"text":"ip 10.0.0.1","version":""}`, sameOrigin)
	var note scratch.Note
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &note) != nil || note.Version == "" {
		t.Fatalf("save scratch: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "PUT", "/api/scratch", `{"text":"stale","version":""}`, sameOrigin); rec.Code != 409 {
		t.Fatalf("stale scratch save: %d", rec.Code)
	}
	crossSite := with(map[string]string{"Origin": "http://evil.example", "Sec-Fetch-Site": "cross-site"})
	if rec := do(h, "PUT", "/api/scratch", `{"text":"x","version":""}`, crossSite); rec.Code != 403 {
		t.Fatalf("cross-site scratch save: %d", rec.Code)
	}
	if rec := do(h, "GET", "/api/scratch", "", auth); rec.Code != 200 || !strings.Contains(rec.Body.String(), "10.0.0.1") {
		t.Fatalf("read scratch: %d %s", rec.Code, rec.Body)
	}

	if rec := do(h, "POST", "/api/ssh/connect", `{"user":"-oProxyCommand=x","host":"10.0.0.5","port":22}`, sameOrigin); rec.Code != 400 {
		t.Fatalf("ssh bad user: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/ssh/connect", `{"user":"deploy","host":"10.0.0.5"}`, crossSite); rec.Code != 403 {
		t.Fatalf("ssh cross-site: %d", rec.Code)
	}
	rec = do(h, "POST", "/api/ssh/connect", `{"user":"deploy","host":"10.0.0.5","port":22}`, sameOrigin)
	var sshHost ssh.Host
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &sshHost) != nil || sshHost.ID == "" {
		t.Fatalf("ssh connect: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "GET", "/api/state", "", auth); !strings.Contains(rec.Body.String(), `"ssh":[{"id":"`+sshHost.ID+`","user":"deploy"`) {
		t.Fatalf("ssh in state: %s", rec.Body)
	}
	if rec := do(h, "POST", "/api/ssh/"+sshHost.ID+"/open", "", sameOrigin); rec.Code != 204 {
		t.Fatalf("ssh open: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/ssh/not-an-id/open", "", sameOrigin); rec.Code != 400 {
		t.Fatalf("ssh open bad id: %d", rec.Code)
	}
	if rec := do(h, "DELETE", "/api/ssh/not-an-id", "", sameOrigin); rec.Code != 400 {
		t.Fatalf("ssh delete bad id: %d", rec.Code)
	}
	if rec := do(h, "DELETE", "/api/ssh/"+sshHost.ID, "", sameOrigin); rec.Code != 204 {
		t.Fatalf("ssh remove: %d", rec.Code)
	}
	if rec := do(h, "DELETE", "/api/ssh/"+sshHost.ID, "", sameOrigin); rec.Code != 404 {
		t.Fatalf("ssh remove twice: %d", rec.Code)
	}

	if rec := do(h, "POST", "/api/today/toggle", `{"index":0,"text":"Changed"}`, sameOrigin); rec.Code != 409 {
		t.Fatalf("stale toggle: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/today/toggle", `{"index":0,"text":"First task"}`, sameOrigin); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"done":true`) {
		t.Fatalf("toggle today: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "POST", "/api/today/toggle", `{"index":0,"text":"x","extra":1}`, sameOrigin); rec.Code != 400 {
		t.Fatalf("unknown field: %d", rec.Code)
	}

	if rec := do(h, "POST", "/api/today/edit", `{"index":0,"text":"First task","newText":"Renamed task"}`, sameOrigin); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Renamed task") {
		t.Fatalf("edit today: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "POST", "/api/today/add", `{"newText":"Second task"}`, sameOrigin); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"index":1`) {
		t.Fatalf("add today: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "POST", "/api/today/add", `{"newText":"   "}`, sameOrigin); rec.Code != 400 {
		t.Fatalf("empty add: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/today/next", `{"newText":"ship it"}`, sameOrigin); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"next":"ship it"`) {
		t.Fatalf("next: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "POST", "/api/today/promote", `{}`, sameOrigin); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"text":"ship it"`) || !strings.Contains(rec.Body.String(), `"next":""`) {
		t.Fatalf("promote next: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "POST", "/api/today/promote", `{}`, sameOrigin); rec.Code != 400 {
		t.Fatalf("promote empty next: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/today/delete", `{"index":2,"text":"ship it"}`, sameOrigin); rec.Code != 200 {
		t.Fatalf("delete promoted: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "POST", "/api/today/delete", `{"index":1,"text":"Second task"}`, sameOrigin); rec.Code != 200 || strings.Contains(rec.Body.String(), "Second task") {
		t.Fatalf("delete today: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "POST", "/api/today/delete", `{"index":0}`, sameOrigin); rec.Code != 400 {
		t.Fatalf("delete without text: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/today/rename-all", `{}`, sameOrigin); rec.Code != 404 {
		t.Fatalf("unknown today op: %d", rec.Code)
	}

	event := `{"title":"Rapat tim","date":"2026-12-10","time":"14:00","minutes":60,"meet":true}`
	if rec := do(h, "POST", "/api/calendar/events", event, sameOrigin); rec.Code != 201 || !strings.Contains(rec.Body.String(), `"id":"evt1"`) {
		t.Fatalf("create event: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "POST", "/api/calendar/events", `{"title":"","date":"2026-12-10","time":"14:00","minutes":60}`, sameOrigin); rec.Code != 400 || !strings.Contains(rec.Body.String(), "title") {
		t.Fatalf("invalid event: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "PUT", "/api/calendar/events/abc_20261210T070000Z", event, sameOrigin); rec.Code != 200 {
		t.Fatalf("update event: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "PUT", "/api/calendar/events/bad%20id", event, sameOrigin); rec.Code != 400 {
		t.Fatalf("bad event id: %d", rec.Code)
	}
	if rec := do(h, "DELETE", "/api/calendar/events/evt1", "", sameOrigin); rec.Code != 204 {
		t.Fatalf("delete event: %d", rec.Code)
	}
	if rec := do(h, "DELETE", "/api/calendar/events/evt1", "", with(map[string]string{"Origin": "https://evil.example"})); rec.Code != 403 {
		t.Fatalf("cross-origin delete: %d", rec.Code)
	}
	writer.err = calendar.ErrNeedsWriteScope
	if rec := do(h, "POST", "/api/calendar/events", event, sameOrigin); rec.Code != 403 || !strings.Contains(rec.Body.String(), "make auth") {
		t.Fatalf("missing write scope: %d %s", rec.Code, rec.Body)
	}

	if rec := do(h, "GET", "/api/calendar?month=2026-13", "", auth); rec.Code != 400 {
		t.Fatalf("bad month: %d", rec.Code)
	}
	if rec := do(h, "GET", "/api/calendar?month=2026-11", "", auth); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"month":"2026-11"`) {
		t.Fatalf("calendar: %d %s", rec.Code, rec.Body)
	}
}
