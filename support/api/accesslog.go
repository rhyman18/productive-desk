package api

import (
	"log/slog"
	"net/http"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/web"
)

// NOTE: outside APP_ENV=local the framework logs requests at debug only, so this keeps deskd's
// policy of logging every change and every failure (bad token, rejected origin, 4xx/5xx) at info.
type AccessLog struct{}

func (AccessLog) Handle(r *web.Request, next web.Next) *web.Response {
	start := time.Now()
	res := next(r)
	status := res.Status
	if status == 0 {
		status = http.StatusOK
	}
	if config.From(r).App.Env != config.Local && (r.Method != http.MethodGet || status >= 400) {
		slog.InfoContext(r, "http request",
			"method", r.Method, "path", r.URL.Path, "status", status, "duration", time.Since(start).Round(time.Millisecond))
	}
	return res
}
