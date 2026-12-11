package feature_test

import (
	"net/http"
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
