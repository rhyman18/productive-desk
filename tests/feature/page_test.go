package feature_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"app/services"
	"app/tests"
)

func TestIndexInjectsTokenAndSetsCSP(t *testing.T) {
	client := tests.New(t)
	token := services.From(client.Context()).Token

	tests.Do(client, "GET", "/", "", nil).
		AssertOK().
		AssertSee(`content="`+token+`"`).
		AssertHeaderContains("Content-Security-Policy", "script-src 'self'").
		AssertHeader("X-Frame-Options", "DENY").
		AssertHeader("Cache-Control", "no-store")

	tests.Do(client, "GET", "/assets/styles.css", "", nil).
		AssertOK().
		AssertHeaderContains("Content-Security-Policy", "default-src 'none'").
		AssertHeader("Cache-Control", "no-cache")
}

func TestGuards(t *testing.T) {
	client := tests.New(t)
	cases := []struct {
		name    string
		method  string
		path    string
		headers map[string]string
		want    int
	}{
		{"rebinding host", "GET", "/", map[string]string{"Host": "evil.example:7777"}, http.StatusForbidden},
		{"rebinding host on asset", "GET", "/assets/styles.css", map[string]string{"Host": "evil.example:7777"}, http.StatusForbidden},
		{"other port", "GET", "/", map[string]string{"Host": "127.0.0.1:9999"}, http.StatusForbidden},
		{"localhost allowed", "GET", "/", map[string]string{"Host": "LOCALHOST:7777"}, http.StatusOK},
		{"missing token", "GET", "/api/nope", map[string]string{"X-Desk-Token": ""}, http.StatusUnauthorized},
		{"wrong token", "GET", "/api/nope", map[string]string{"X-Desk-Token": "nope"}, http.StatusUnauthorized},
		{"valid token reaches the API", "GET", "/api/nope", nil, http.StatusNotFound},
	}
	for _, c := range cases {
		res := tests.Do(client, c.method, c.path, "", c.headers)
		if res.Status != c.want {
			t.Errorf("%s: status %d, want %d (%s)", c.name, res.Status, c.want, res.Body)
		}
	}
	tests.Do(client, "GET", "/api/nope", "", map[string]string{"X-Desk-Token": ""}).
		AssertExactJSON(map[string]string{"error": "unauthorized"}).
		AssertHeader("Cache-Control", "no-store")
}

func TestRequestsThatChangeOrFailAreLogged(t *testing.T) {
	client := tests.New(t)
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	tests.Do(client, "GET", "/api/state", "", nil).AssertOK()
	tests.Do(client, "GET", "/api/state", "", map[string]string{"X-Desk-Token": "nope"}).AssertUnauthorized()
	tests.Do(client, "PUT", "/api/scratch", `{"text":"x","version":""}`, map[string]string{"Content-Type": "application/json"}).AssertOK()

	logs := buf.String()
	if strings.Count(logs, `msg="http request"`) != 2 ||
		!strings.Contains(logs, "method=GET path=/api/state status=401") ||
		!strings.Contains(logs, "method=PUT path=/api/scratch status=200") {
		t.Fatalf("access log:\n%s", logs)
	}
}
