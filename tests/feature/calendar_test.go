package feature_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/internal/calendar"
	deskconfig "app/internal/config"
	"app/services"
	"app/tests"
)

const eventBody = `{"title":"Rapat tim","date":"2026-12-10","time":"14:00","minutes":60}`

func TestCalendarWithoutGoogle(t *testing.T) {
	client := tests.New(t)

	tests.Do(client, "GET", "/api/calendar?month=2026-13", "", nil).AssertBadRequest().AssertExactJSON(map[string]string{"error": "month must look like 2026-11"})
	tests.Do(client, "GET", "/api/calendar?month=2026-11", "", nil).AssertOK().
		AssertJSONPath("month", "2026-11").AssertJSONPath("status", calendar.StatusNotConfigured).AssertJSONPath("canWrite", false)
	tests.Do(client, "POST", "/api/calendar/events", eventBody, sameOrigin).AssertConflict().AssertExactJSON(map[string]string{"error": "Google Calendar belum terhubung"})
	tests.Do(client, "POST", "/api/calendar/events", `{"title":"","date":"2026-12-10","time":"14:00","minutes":60}`, sameOrigin).AssertBadRequest().AssertSee("title")
	tests.Do(client, "POST", "/api/calendar/events", `{"title":"x","bogus":1}`, sameOrigin).AssertBadRequest()
	tests.Do(client, "PUT", "/api/calendar/events/bad%20id", eventBody, sameOrigin).AssertBadRequest().AssertExactJSON(map[string]string{"error": "invalid event id"})
	tests.Do(client, "DELETE", "/api/calendar/events/evt1", "", map[string]string{"Origin": "https://evil.example"}).AssertForbidden()
}

// fakeGoogle serves the token and Calendar endpoints and points the client's Google at it.
func fakeGoogle(t *testing.T, client *laraveltest.Client, tok calendar.Token, events http.HandlerFunc) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "rt-1" {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, `{"access_token":"fresh","expires_in":3600,"token_type":"Bearer"}`)
	})
	mux.HandleFunc("/calendars/primary/events", events)
	mux.HandleFunc("/calendars/primary/events/{id}", events)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	s := services.From(client.Context())
	secret := fmt.Sprintf(`{"installed":{"client_id":"cid","client_secret":"cs","token_uri":"%s/token"}}`, srv.URL)
	if err := os.WriteFile(filepath.Join(s.Dir, "google-client.json"), []byte(secret), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (calendar.DBStore{}).Save(client.Context(), tok); err != nil {
		t.Fatal(err)
	}
	s.Google.HTTP, s.Google.APIBase = srv.Client(), srv.URL
}

func TestCalendarRefreshesTokenIntoDatabaseAndWrites(t *testing.T) {
	client := tests.NewDesk(t, func(c *deskconfig.Config) { c.HolidayCalendar = "" })
	var calls []string
	fakeGoogle(t, client, calendar.Token{AccessToken: "stale", RefreshToken: "rt-1", Scope: calendar.Scope, Expiry: time.Now().Add(-time.Hour)},
		func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer fresh" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			calls = append(calls, r.Method+" "+r.URL.Path)
			switch r.Method {
			case http.MethodGet:
				fmt.Fprint(w, `{"items":[{"id":"e1","summary":"Standup","start":{"dateTime":"2026-11-30T09:30:00+07:00"},"end":{"dateTime":"2026-11-30T09:45:00+07:00"}}]}`)
			case http.MethodDelete:
				w.WriteHeader(http.StatusNoContent)
			default:
				fmt.Fprint(w, `{"id":"evt1","summary":"Rapat tim","start":{"dateTime":"2026-12-10T14:00:00+07:00"},"end":{"dateTime":"2026-12-10T15:00:00+07:00"}}`)
			}
		})

	tests.Do(client, "GET", "/api/calendar?month=2026-11", "", nil).AssertOK().
		AssertJSONPath("status", calendar.StatusOK).AssertJSONPath("canWrite", true).AssertJSONPath("events.0.title", "Standup")
	client.AssertDatabaseHas("google_tokens", db.Values{"access_token": "fresh", "refresh_token": "rt-1", "scope": calendar.Scope})

	tests.Do(client, "POST", "/api/calendar/events", eventBody, sameOrigin).AssertCreated().AssertJSONPath("id", "evt1")
	tests.Do(client, "PUT", "/api/calendar/events/abc_20261210T070000Z", eventBody, sameOrigin).AssertOK()
	tests.Do(client, "DELETE", "/api/calendar/events/evt1", "", sameOrigin).AssertNoContent()
	if len(calls) != 5 || calls[2] != "POST /calendars/primary/events" || calls[3] != "PATCH /calendars/primary/events/abc_20261210T070000Z" || calls[4] != "DELETE /calendars/primary/events/evt1" {
		t.Fatalf("google calls = %q", calls)
	}
}

func TestCalendarReadOnlyTokenNeedsAuth(t *testing.T) {
	client := tests.NewDesk(t, func(c *deskconfig.Config) { c.HolidayCalendar = "" })
	fakeGoogle(t, client, calendar.Token{AccessToken: "fresh", RefreshToken: "rt-1", Scope: calendar.Scope + ".readonly", Expiry: time.Now().Add(time.Hour)},
		func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet {
				fmt.Fprint(w, `{"items":[]}`)
				return
			}
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"error":{"details":[{"reason":"ACCESS_TOKEN_SCOPE_INSUFFICIENT"}]}}`)
		})

	tests.Do(client, "GET", "/api/calendar", "", nil).AssertOK().AssertJSONPath("canWrite", false)
	tests.Do(client, "POST", "/api/calendar/events", eventBody, sameOrigin).AssertForbidden().AssertSee("make auth")
}
