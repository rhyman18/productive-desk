package tests

import (
	"net/http/httptest"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/bootstrap"
	"app/services"
)

// Host is the address the dashboard is served from in tests; HostGuard rejects any other.
const Host = "127.0.0.1:7777"

func New(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	with = append([]laraveltest.Option{
		laraveltest.Env(map[string]string{
			"APP_ENV":              "testing",
			"APP_DEBUG":            "true",
			"BROADCAST_CONNECTION": "discard",
			"CACHE_STORE":          "memory",
			"DESK_HOME":            t.TempDir(),
			"FEATURE_STORE":        "memory",
			"MAIL_MAILER":          "log",
			"OTEL_SDK_DISABLED":    "true",
			"QUEUE_CONNECTION":     "sync",
			"SEARCH_ENGINE":        "database",
			"SERVER_PORT":          "7777",
			"SESSION_DRIVER":       "memory",
			"SMS_SENDER":           "log",
			"WORKFLOW_STORE":       "memory",
		}),
		laraveltest.RefreshDatabase,
	}, with...)

	return laraveltest.New(t, bootstrap.Options(), with...)
}

// Do sends a request the way the dashboard does: to Host, with the API token unless headers
// override it. A "Host" entry in headers replaces the request's Host.
func Do(client *laraveltest.Client, method, path, body string, headers map[string]string) *webtest.Response {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = Host
	req.Header.Set("X-Desk-Token", services.From(client.Context()).Token)
	for k, v := range headers {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	return client.Do(req)
}
