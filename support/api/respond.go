package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"go.laravel.com/web"

	"app/internal/apps"
	"app/internal/calendar"
	"app/internal/pomodoro"
	"app/internal/projects"
	"app/internal/scratch"
	"app/internal/ssh"
	"app/internal/system"
	"app/internal/today"
)

type Error struct {
	Status int
	Msg    string
}

func (e Error) Error() string { return e.Msg }

func BadRequest(msg string) error { return Error{http.StatusBadRequest, msg} }

// NOTE: encoding/json v1 on purpose: web.JSON uses json/v2, whose omitempty and nil-slice
// output differ, and the dashboard JS reads these payloads as v1 produced them.
func JSON(v any, status int) *web.Response {
	body, err := json.Marshal(v)
	if err != nil {
		return web.Fail(err)
	}
	return &web.Response{
		Status: status,
		Header: http.Header{"Content-Type": {"application/json"}},
		Body:   append(body, '\n'),
	}
}

func OK(v any) *web.Response { return JSON(v, http.StatusOK) }

func Decode(r *web.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return BadRequest("invalid JSON body")
	}
	return nil
}

func Fail(r *web.Request, err error) *web.Response {
	var ae Error
	if !errors.As(err, &ae) {
		ae = classify(err)
	}
	if ae.Status == http.StatusInternalServerError {
		slog.ErrorContext(r, "request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	}
	return JSON(map[string]string{"error": ae.Msg}, ae.Status)
}

func classify(err error) Error {
	switch {
	case errors.Is(err, apps.ErrNotFound), errors.Is(err, projects.ErrNotFound), errors.Is(err, today.ErrNotFound):
		return Error{http.StatusNotFound, "not found"}
	case errors.Is(err, projects.ErrInvalid), errors.Is(err, pomodoro.ErrInvalid):
		return Error{http.StatusBadRequest, "invalid request"}
	case errors.Is(err, today.ErrInvalidText):
		return Error{http.StatusBadRequest, "task text must be 1-200 characters"}
	case errors.Is(err, today.ErrConflict):
		return Error{http.StatusConflict, "task changed, refresh and try again"}
	case errors.Is(err, today.ErrNoHistory):
		return Error{http.StatusNotFound, "belum ada riwayat task"}
	case errors.Is(err, scratch.ErrConflict):
		return Error{http.StatusConflict, "catatan diubah di luar dashboard"}
	case errors.Is(err, scratch.ErrTooLong):
		return Error{http.StatusBadRequest, "catatan terlalu panjang (maks 8 KB)"}
	case errors.Is(err, ssh.ErrInvalid):
		return Error{http.StatusBadRequest, "username, IP, atau port tidak valid"}
	case errors.Is(err, ssh.ErrNotFound):
		return Error{http.StatusNotFound, "shortcut SSH tidak ditemukan"}
	case errors.Is(err, system.ErrUnknownDevice):
		return Error{http.StatusNotFound, "device tidak ditemukan"}
	case errors.Is(err, system.ErrNotInstalled):
		return Error{http.StatusNotFound, "scrcpy belum terpasang"}
	case errors.Is(err, system.ErrInvalidAddress):
		return Error{http.StatusBadRequest, "IP atau port tidak valid"}
	case errors.Is(err, system.ErrNoInstallScript):
		return Error{http.StatusNotFound, "script install APK tidak ditemukan, cek apkInstallScript di config.json"}
	case errors.Is(err, system.ErrServerDown):
		return Error{http.StatusConflict, "adb server belum jalan, klik Start di tab Android"}
	case errors.As(err, new(system.ConnectError)):
		return Error{http.StatusBadGateway, err.Error()}
	case errors.Is(err, calendar.ErrInvalidInput):
		return Error{http.StatusBadRequest, err.Error()}
	case errors.Is(err, calendar.ErrNeedsWriteScope):
		return Error{http.StatusForbidden, "izin tulis Google Calendar belum ada, jalankan make auth di ~/Work/desk"}
	case errors.Is(err, calendar.ErrForbidden):
		return Error{http.StatusForbidden, "Google menolak mengubah event ini"}
	case errors.Is(err, calendar.ErrEventNotFound):
		return Error{http.StatusNotFound, "event tidak ditemukan"}
	case errors.Is(err, calendar.ErrNotConnected), errors.Is(err, calendar.ErrNotConfigured):
		return Error{http.StatusConflict, "Google Calendar belum terhubung"}
	default:
		return Error{http.StatusInternalServerError, "internal error"}
	}
}
