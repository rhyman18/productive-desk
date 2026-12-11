package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"desk/internal/apps"
	"desk/internal/calendar"
	"desk/internal/dashboard"
	"desk/internal/pomodoro"
	"desk/internal/projects"
	"desk/internal/scratch"
	"desk/internal/ssh"
	"desk/internal/system"
	"desk/internal/today"
)

// NOTE: handlers depend on these consumer-side interfaces, each listing only the methods its
// routes call, so the transport layer never reaches into a service beyond its API.
type (
	stateReader interface {
		State(ctx context.Context) dashboard.State
	}
	pomodoroTimer interface {
		Toggle() (pomodoro.View, error)
		Extend(d time.Duration) (pomodoro.View, error)
		Skip() (pomodoro.View, error)
		Reset() (pomodoro.View, error)
		SetPreset(i int) (pomodoro.View, error)
	}
	appOpener interface {
		OpenApp(ctx context.Context, id string) error
		OpenFolder(ctx context.Context, id string) error
	}
	projectOpener interface {
		Open(ctx context.Context, name string) error
	}
	todayList interface {
		Toggle(index int, text string) (today.Today, error)
		Edit(index int, text, newText string) (today.Today, error)
		Remove(index int, text string) (today.Today, error)
		Add(text string) (today.Today, error)
		SetNext(text string) (today.Today, error)
		Promote() (today.Today, error)
		Open(ctx context.Context) error
		OpenDone(ctx context.Context) error
	}
	calendarService interface {
		Month(ctx context.Context, year int, month time.Month) calendar.MonthView
		Create(ctx context.Context, in calendar.EventInput) (calendar.Event, error)
		Update(ctx context.Context, eventID string, in calendar.EventInput) (calendar.Event, error)
		Delete(ctx context.Context, eventID string) error
	}
	adbControl interface {
		Connect(ctx context.Context, ip string, port int) error
		Reconnect(ctx context.Context, serial string) error
		Mirror(serial string) error
		Logcat(ctx context.Context, serial string) error
		InstallAPK(ctx context.Context) error
		StartServer(ctx context.Context) error
	}
	scratchpad interface {
		Read() (scratch.Note, error)
		Write(text, version string) (scratch.Note, error)
	}
	sshShortcuts interface {
		Connect(ctx context.Context, in ssh.Host) (ssh.Host, error)
		Open(ctx context.Context, id string) error
		Remove(id string) error
	}
)

type Deps struct {
	Dashboard stateReader
	Pomodoro  pomodoroTimer
	Apps      appOpener
	Projects  projectOpener
	Today     todayList
	Calendar  calendarService
	ADB       adbControl
	Scratch   scratchpad
	SSH       sshShortcuts
	Web       fs.FS
	Token     string
	Port      int
	Log       *slog.Logger
	Now       func() time.Time
}

type handlers struct {
	Deps
	index []byte
}

var (
	idPattern      = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
	sshIDPattern   = regexp.MustCompile(`^[a-f0-9]{12}$`)
	eventIDPattern = regexp.MustCompile(`^[A-Za-z0-9_@.\-]{1,1000}$`)
)

func New(d Deps) (http.Handler, error) {
	raw, err := fs.ReadFile(d.Web, "index.html")
	if err != nil {
		return nil, fmt.Errorf("load index.html: %w", err)
	}
	if !strings.Contains(string(raw), "{{TOKEN}}") {
		return nil, errors.New("index.html is missing the {{TOKEN}} placeholder")
	}
	assets, err := fs.Sub(d.Web, "assets")
	if err != nil {
		return nil, fmt.Errorf("load assets: %w", err)
	}
	h := &handlers{Deps: d, index: []byte(strings.ReplaceAll(string(raw), "{{TOKEN}}", d.Token))}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", h.serveIndex)
	mux.Handle("GET /assets/", http.StripPrefix("/assets/", http.FileServerFS(assets)))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })

	mux.Handle("GET /api/state", h.api(h.state))
	mux.Handle("GET /api/calendar", h.api(h.calendar))
	mux.Handle("POST /api/calendar/events", h.api(h.createEvent))
	mux.Handle("PUT /api/calendar/events/{id}", h.api(h.updateEvent))
	mux.Handle("DELETE /api/calendar/events/{id}", h.api(h.deleteEvent))
	mux.Handle("POST /api/pomodoro/{action}", h.api(h.pomodoro))
	mux.Handle("POST /api/open/app/{id}", h.api(h.openApp))
	mux.Handle("POST /api/open/folder/{id}", h.api(h.openFolder))
	mux.Handle("POST /api/open/project/{name}", h.api(h.openProject))
	mux.Handle("POST /api/open/today", h.api(h.openToday))
	mux.Handle("POST /api/open/done", h.api(h.openDone))
	mux.Handle("POST /api/today/{op}", h.api(h.editToday))
	mux.Handle("POST /api/adb/connect", h.api(h.adbConnect))
	mux.Handle("POST /api/adb/start", h.api(h.adbStart))
	mux.Handle("POST /api/adb/install", h.api(h.adbInstall))
	mux.Handle("POST /api/adb/{serial}/{action}", h.api(h.adbAction))
	mux.Handle("GET /api/scratch", h.api(h.getScratch))
	mux.Handle("PUT /api/scratch", h.api(h.putScratch))
	mux.Handle("POST /api/ssh/connect", h.api(h.sshConnect))
	mux.Handle("POST /api/ssh/{id}/open", h.api(h.sshOpen))
	mux.Handle("DELETE /api/ssh/{id}", h.api(h.sshRemove))

	var handler http.Handler = mux
	handler = securityHeaders(handler)
	handler = hostGuard(d.Port, handler)
	handler = logRequests(d.Log, handler)
	return handler, nil
}

func (h *handlers) serveIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(h.index)
}

type apiFunc func(w http.ResponseWriter, r *http.Request) error

type apiError struct {
	status int
	msg    string
}

func (e apiError) Error() string { return e.msg }

func badRequest(msg string) error { return apiError{http.StatusBadRequest, msg} }

func (h *handlers) api(fn apiFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !validToken(r.Header.Get("X-Desk-Token"), h.Token) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		if r.Method != http.MethodGet && !sameOrigin(r, h.Port) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "cross-origin request rejected"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)

		err := fn(w, r)
		if err == nil {
			return
		}
		var ae apiError
		switch {
		case errors.As(err, &ae):
		case errors.Is(err, apps.ErrNotFound), errors.Is(err, projects.ErrNotFound), errors.Is(err, today.ErrNotFound):
			ae = apiError{http.StatusNotFound, "not found"}
		case errors.Is(err, projects.ErrInvalid), errors.Is(err, pomodoro.ErrInvalid):
			ae = apiError{http.StatusBadRequest, "invalid request"}
		case errors.Is(err, today.ErrInvalidText):
			ae = apiError{http.StatusBadRequest, "task text must be 1-200 characters"}
		case errors.Is(err, calendar.ErrInvalidInput):
			ae = apiError{http.StatusBadRequest, err.Error()}
		case errors.Is(err, calendar.ErrNeedsWriteScope):
			ae = apiError{http.StatusForbidden, "izin tulis Google Calendar belum ada, jalankan make auth di ~/Work/desk"}
		case errors.Is(err, calendar.ErrForbidden):
			ae = apiError{http.StatusForbidden, "Google menolak mengubah event ini"}
		case errors.Is(err, calendar.ErrEventNotFound):
			ae = apiError{http.StatusNotFound, "event tidak ditemukan"}
		case errors.Is(err, calendar.ErrNotConnected), errors.Is(err, calendar.ErrNotConfigured):
			ae = apiError{http.StatusConflict, "Google Calendar belum terhubung"}
		case errors.Is(err, today.ErrConflict):
			ae = apiError{http.StatusConflict, "today.md changed, refresh and try again"}
		case errors.Is(err, today.ErrNoHistory):
			ae = apiError{http.StatusNotFound, "belum ada riwayat task"}
		case errors.Is(err, system.ErrUnknownDevice):
			ae = apiError{http.StatusNotFound, "device tidak ditemukan"}
		case errors.Is(err, system.ErrNotInstalled):
			ae = apiError{http.StatusNotFound, "scrcpy belum terpasang"}
		case errors.Is(err, system.ErrInvalidAddress):
			ae = apiError{http.StatusBadRequest, "IP atau port tidak valid"}
		case errors.Is(err, system.ErrNoInstallScript):
			ae = apiError{http.StatusNotFound, "script install APK tidak ditemukan, cek apkInstallScript di config.json"}
		case errors.Is(err, system.ErrServerDown):
			ae = apiError{http.StatusConflict, "adb server belum jalan, klik Start di tab Android"}
		case errors.As(err, new(system.ConnectError)):
			ae = apiError{http.StatusBadGateway, err.Error()}
		case errors.Is(err, scratch.ErrConflict):
			ae = apiError{http.StatusConflict, "catatan diubah di luar dashboard"}
		case errors.Is(err, ssh.ErrInvalid):
			ae = apiError{http.StatusBadRequest, "username, IP, atau port tidak valid"}
		case errors.Is(err, ssh.ErrNotFound):
			ae = apiError{http.StatusNotFound, "shortcut SSH tidak ditemukan"}
		case errors.Is(err, scratch.ErrTooLong):
			ae = apiError{http.StatusBadRequest, "catatan terlalu panjang (maks 8 KB)"}
		default:
			h.Log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
			ae = apiError{http.StatusInternalServerError, "internal error"}
		}
		writeJSON(w, ae.status, map[string]string{"error": ae.msg})
	})
}

func (h *handlers) state(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, http.StatusOK, h.Dashboard.State(r.Context()))
	return nil
}

func (h *handlers) calendar(w http.ResponseWriter, r *http.Request) error {
	now := h.Now()
	year, month := now.Year(), now.Month()
	if v := r.URL.Query().Get("month"); v != "" {
		t, err := time.ParseInLocation("2006-01", v, time.Local)
		if err != nil || t.Year() < 2000 || t.Year() > 2100 {
			return badRequest("month must look like 2026-11")
		}
		year, month = t.Year(), t.Month()
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, h.Calendar.Month(ctx, year, month))
	return nil
}

func (h *handlers) createEvent(w http.ResponseWriter, r *http.Request) error {
	var in calendar.EventInput
	if err := decodeJSON(r, &in); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	ev, err := h.Calendar.Create(ctx, in)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, ev)
	return nil
}

func (h *handlers) updateEvent(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if !eventIDPattern.MatchString(id) {
		return badRequest("invalid event id")
	}
	var in calendar.EventInput
	if err := decodeJSON(r, &in); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	ev, err := h.Calendar.Update(ctx, id, in)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, ev)
	return nil
}

func (h *handlers) deleteEvent(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if !eventIDPattern.MatchString(id) {
		return badRequest("invalid event id")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if err := h.Calendar.Delete(ctx, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *handlers) pomodoro(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Preset  int `json:"preset"`
		Minutes int `json:"minutes"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			return err
		}
	}

	var (
		v   pomodoro.View
		err error
	)
	switch r.PathValue("action") {
	case "toggle":
		v, err = h.Pomodoro.Toggle()
	case "extend":
		v, err = h.Pomodoro.Extend(time.Duration(body.Minutes) * time.Minute)
	case "skip":
		v, err = h.Pomodoro.Skip()
	case "reset":
		v, err = h.Pomodoro.Reset()
	case "preset":
		v, err = h.Pomodoro.SetPreset(body.Preset)
	default:
		return apiError{http.StatusNotFound, "unknown action"}
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, v)
	return nil
}

func (h *handlers) openApp(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if !idPattern.MatchString(id) {
		return badRequest("invalid app id")
	}
	if err := h.Apps.OpenApp(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *handlers) openFolder(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if !idPattern.MatchString(id) {
		return badRequest("invalid folder id")
	}
	if err := h.Apps.OpenFolder(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *handlers) openProject(w http.ResponseWriter, r *http.Request) error {
	if err := h.Projects.Open(r.Context(), r.PathValue("name")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *handlers) openToday(w http.ResponseWriter, r *http.Request) error {
	if err := h.Today.Open(r.Context()); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *handlers) adbAction(w http.ResponseWriter, r *http.Request) error {
	serial := r.PathValue("serial")
	var err error
	switch r.PathValue("action") {
	case "mirror":
		err = h.ADB.Mirror(serial)
	case "reconnect":
		err = h.ADB.Reconnect(r.Context(), serial)
	case "logcat":
		err = h.ADB.Logcat(r.Context(), serial)
	default:
		return apiError{http.StatusNotFound, "unknown action"}
	}
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *handlers) adbConnect(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		IP   string `json:"ip"`
		Port int    `json:"port"`
	}
	if err := decodeJSON(r, &in); err != nil {
		return err
	}
	if err := h.ADB.Connect(r.Context(), in.IP, in.Port); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *handlers) adbInstall(w http.ResponseWriter, r *http.Request) error {
	if err := h.ADB.InstallAPK(r.Context()); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *handlers) adbStart(w http.ResponseWriter, r *http.Request) error {
	if err := h.ADB.StartServer(r.Context()); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *handlers) sshConnect(w http.ResponseWriter, r *http.Request) error {
	var in ssh.Host
	if err := decodeJSON(r, &in); err != nil {
		return err
	}
	in.ID = ""
	host, err := h.SSH.Connect(r.Context(), in)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, host)
	return nil
}

func (h *handlers) sshOpen(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if !sshIDPattern.MatchString(id) {
		return badRequest("invalid ssh id")
	}
	if err := h.SSH.Open(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *handlers) sshRemove(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if !sshIDPattern.MatchString(id) {
		return badRequest("invalid ssh id")
	}
	if err := h.SSH.Remove(id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *handlers) getScratch(w http.ResponseWriter, r *http.Request) error {
	note, err := h.Scratch.Read()
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, note)
	return nil
}

func (h *handlers) putScratch(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Text    string `json:"text"`
		Version string `json:"version"`
	}
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	note, err := h.Scratch.Write(req.Text, req.Version)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, note)
	return nil
}

func (h *handlers) openDone(w http.ResponseWriter, r *http.Request) error {
	if err := h.Today.OpenDone(r.Context()); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *handlers) editToday(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Index   int    `json:"index"`
		Text    string `json:"text"`
		NewText string `json:"newText"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if body.Index < 0 || body.Index > 500 || len(body.Text) > 1000 || len(body.NewText) > 1000 {
		return badRequest("invalid task")
	}
	needsTask := func() error {
		if body.Text == "" {
			return badRequest("invalid task")
		}
		return nil
	}

	var (
		t   today.Today
		err error
	)
	switch op := r.PathValue("op"); op {
	case "toggle":
		if err = needsTask(); err == nil {
			t, err = h.Today.Toggle(body.Index, body.Text)
		}
	case "edit":
		if err = needsTask(); err == nil {
			t, err = h.Today.Edit(body.Index, body.Text, body.NewText)
		}
	case "delete":
		if err = needsTask(); err == nil {
			t, err = h.Today.Remove(body.Index, body.Text)
		}
	case "add":
		t, err = h.Today.Add(body.NewText)
	case "next":
		t, err = h.Today.SetNext(body.NewText)
	case "promote":
		t, err = h.Today.Promote()
	default:
		return apiError{http.StatusNotFound, "unknown action"}
	}
	if err != nil {
		return err
	}
	h.Log.Info("today updated", "op", r.PathValue("op"), "tasks", len(t.Tasks))
	writeJSON(w, http.StatusOK, t)
	return nil
}

func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return badRequest("invalid JSON body")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func validToken(got, want string) bool {
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// NOTE: deskd listens on localhost, so any website open in the browser can try to call it.
// The Host check blocks DNS-rebinding, and Origin/Sec-Fetch-Site blocks cross-site POSTs.
func hostGuard(port int, next http.Handler) http.Handler {
	allowed := map[string]bool{
		fmt.Sprintf("127.0.0.1:%d", port): true,
		fmt.Sprintf("localhost:%d", port): true,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed[strings.ToLower(r.Host)] {
			http.Error(w, "invalid host", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func sameOrigin(r *http.Request, port int) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	return origin == fmt.Sprintf("http://127.0.0.1:%d", port) || origin == fmt.Sprintf("http://localhost:%d", port)
}

func securityHeaders(next http.Handler) http.Handler {
	const csp = "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; img-src 'self' data:; " +
		"connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func logRequests(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		level := slog.LevelDebug
		if r.Method != http.MethodGet || rec.status >= 400 {
			level = slog.LevelInfo
		}
		log.Log(r.Context(), level, "http request",
			"method", r.Method, "path", r.URL.Path, "status", rec.status, "duration", time.Since(start).Round(time.Millisecond))
	})
}
