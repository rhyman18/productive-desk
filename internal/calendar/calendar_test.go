package calendar

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const eventsJSON = `{"items":[
  {"id":"1","status":"confirmed","summary":"Daily standup","start":{"dateTime":"2026-11-30T09:30:00+07:00"},"end":{"dateTime":"2026-11-30T09:45:00+07:00"},"hangoutLink":"https://meet.example"},
  {"id":"2","status":"cancelled","summary":"Gone","start":{"dateTime":"2026-11-30T10:00:00+07:00"},"end":{"dateTime":"2026-11-30T11:00:00+07:00"}},
  {"id":"3","summary":"Offsite","description":"Hari libur nasional","start":{"date":"2026-12-02"},"end":{"date":"2026-12-04"}},
  {"id":"4","summary":"","eventType":"workingLocation","start":{"date":"2026-11-30"},"end":{"date":"2026-12-01"}}
]}`

type memTokens struct{ tok *Token }

func (m *memTokens) Load(context.Context) (Token, error) {
	if m.tok == nil {
		return Token{}, ErrNotConnected
	}
	return *m.tok, nil
}

func (m *memTokens) Save(_ context.Context, t Token) error {
	m.tok = &t
	return nil
}

func setupGoogle(t *testing.T, tokenExpiry time.Time) (*Google, *int) {
	t.Helper()
	refreshes := 0
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "rt-1" {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		refreshes++
		fmt.Fprint(w, `{"access_token":"fresh","expires_in":3600,"token_type":"Bearer"}`)
	})
	mux.HandleFunc("GET /calendars/primary/events", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fresh" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Query().Get("singleEvents") != "true" {
			t.Errorf("singleEvents not set")
		}
		fmt.Fprint(w, eventsJSON)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	secret := fmt.Sprintf(`{"installed":{"client_id":"cid","client_secret":"cs","token_uri":"%s/token"}}`, srv.URL)
	os.WriteFile(filepath.Join(dir, "client.json"), []byte(secret), 0o600)
	tokens := &memTokens{}
	if err := tokens.Save(context.Background(), Token{AccessToken: "stale", RefreshToken: "rt-1", Expiry: tokenExpiry}); err != nil {
		t.Fatal(err)
	}
	return &Google{SecretPath: filepath.Join(dir, "client.json"), Tokens: tokens, HTTP: srv.Client(), APIBase: srv.URL}, &refreshes
}

func TestGoogleRefreshesAndParsesEvents(t *testing.T) {
	g, refreshes := setupGoogle(t, time.Now().Add(-time.Hour))
	events, err := g.Events(context.Background(), "primary", time.Now(), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if *refreshes != 1 {
		t.Fatalf("refreshes = %d", *refreshes)
	}
	if events[1].Description != "Hari libur nasional" {
		t.Fatalf("description not parsed: %q", events[1].Description)
	}
	if len(events) != 2 {
		t.Fatalf("events = %+v", events)
	}
	if !events[0].Meet || events[0].Title != "Daily standup" || events[0].AllDay {
		t.Fatalf("first event = %+v", events[0])
	}
	if !events[1].AllDay || events[1].Start.Format("2006-01-02") != "2026-12-02" {
		t.Fatalf("all-day event = %+v", events[1])
	}

	saved, _ := g.Tokens.Load(context.Background())
	if saved.AccessToken != "fresh" || saved.RefreshToken != "rt-1" {
		t.Fatalf("refreshed token not persisted: %+v", saved)
	}
}

func TestGoogleRetriesAfterUnauthorized(t *testing.T) {
	g, refreshes := setupGoogle(t, time.Now().Add(time.Hour))
	if _, err := g.Events(context.Background(), "primary", time.Now(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if *refreshes != 1 {
		t.Fatalf("expected a refresh after 401, got %d", *refreshes)
	}
}

func TestGoogleStatuses(t *testing.T) {
	dir := t.TempDir()
	g := &Google{SecretPath: filepath.Join(dir, "missing.json"), Tokens: &memTokens{}}
	if _, err := g.Events(context.Background(), "primary", time.Now(), time.Now()); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("err = %v, want ErrNotConfigured", err)
	}
	os.WriteFile(g.SecretPath, []byte(`{"installed":{"client_id":"a","client_secret":"b"}}`), 0o600)
	if _, err := g.Events(context.Background(), "primary", time.Now(), time.Now()); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("err = %v, want ErrNotConnected", err)
	}
}

type fakeSource struct {
	calls    int
	events   []Event
	holidays []Event
	err      error
}

func (f *fakeSource) Events(_ context.Context, calendarID string, _, _ time.Time) ([]Event, error) {
	f.calls++
	if calendarID == "holidays" {
		return f.holidays, f.err
	}
	return f.events, f.err
}

func TestServiceMonthEventDaysAndCache(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.Local)
	src := &fakeSource{events: []Event{
		{Title: "Standup", Start: now.Add(-30 * time.Minute), End: now.Add(-15 * time.Minute)},
		{Title: "Offsite", Start: time.Date(2026, 12, 2, 0, 0, 0, 0, time.Local), End: time.Date(2026, 12, 4, 0, 0, 0, 0, time.Local), AllDay: true},
	}}
	src.holidays = []Event{
		{Title: "Hari Raya Natal", Description: "Hari libur nasional", Start: time.Date(2026, 12, 25, 0, 0, 0, 0, time.Local), End: time.Date(2026, 12, 26, 0, 0, 0, 0, time.Local), AllDay: true},
		{Title: "Malam Tahun Baru", Description: "Perayaan\nUntuk menyembunyikan ...", Start: time.Date(2026, 12, 31, 0, 0, 0, 0, time.Local), End: time.Date(2027, 1, 1, 0, 0, 0, 0, time.Local), AllDay: true},
		{Title: "Cuti Bersama", Description: "Hari libur nasional", Start: time.Date(2026, 12, 2, 0, 0, 0, 0, time.Local), End: time.Date(2026, 12, 3, 0, 0, 0, 0, time.Local), AllDay: true},
	}
	s := NewService(src, nil, "primary", "holidays", 5*time.Minute, func() time.Time { return now }, slog.New(slog.NewTextHandler(io.Discard, nil)))

	v := s.Month(context.Background(), 2026, time.November)
	if v.Status != StatusOK || v.Month != "2026-11" || len(v.Upcoming) != 2 || len(v.Events) != 2 || v.SyncedAt == nil {
		t.Fatalf("view = %+v", v)
	}
	if len(v.Holidays) != 1 || v.Holidays[0].Date != "2026-12-02" || !v.Holidays[0].DayOff {
		t.Fatalf("holidays in November grid = %+v", v.Holidays)
	}
	dec := s.Month(context.Background(), 2026, time.December)
	byDate := map[string]Holiday{}
	for _, h := range dec.Holidays {
		byDate[h.Date] = h
	}
	if !byDate["2026-12-25"].DayOff || byDate["2026-12-31"].DayOff || byDate["2026-12-31"].Name != "Malam Tahun Baru" {
		t.Fatalf("december holidays = %+v", dec.Holidays)
	}
	want := []string{"2026-11-30", "2026-12-02", "2026-12-03"}
	if fmt.Sprint(v.EventDays) != fmt.Sprint(want) {
		t.Fatalf("event days = %v, want %v", v.EventDays, want)
	}
	calls := src.calls
	s.Month(context.Background(), 2026, time.November)
	if src.calls != calls {
		t.Fatalf("expected cached call, source called %d more times", src.calls-calls)
	}
}

func TestServiceReportsStatus(t *testing.T) {
	now := time.Now()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cases := map[error]string{
		ErrNotConfigured:       StatusNotConfigured,
		ErrNotConnected:        StatusNotConnected,
		errors.New("http 500"): StatusSyncFailed,
	}
	for err, want := range cases {
		s := NewService(&fakeSource{err: err}, nil, "primary", "holidays", time.Minute, func() time.Time { return now }, log)
		if got := s.Month(context.Background(), now.Year(), now.Month()); got.Status != want || got.EventDays == nil || got.Upcoming == nil || got.Holidays == nil || got.Events == nil {
			t.Fatalf("err %v: view = %+v, want status %s", err, got, want)
		}
	}
}

func TestGoogleUsesTokenSavedByAnotherProcess(t *testing.T) {
	g, refreshes := setupGoogle(t, time.Now().Add(time.Hour))
	ctx := context.Background()
	if _, err := g.Events(ctx, "primary", time.Now(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if g.CanWrite(ctx) {
		t.Fatal("read-only token reported as writable")
	}

	g.Tokens.Save(ctx, Token{AccessToken: "fresh", RefreshToken: "rt-1", Scope: Scope, Expiry: time.Now().Add(time.Hour)})
	if !g.CanWrite(ctx) {
		t.Fatal("token saved by `make auth` was not picked up")
	}
	if _, err := g.Events(ctx, "primary", time.Now(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if saved, _ := g.Tokens.Load(ctx); saved.Scope != Scope || *refreshes != 1 {
		t.Fatalf("saved = %+v, refreshes = %d", saved, *refreshes)
	}
}

func TestGoogleRefreshKeepsTokenSavedMeanwhile(t *testing.T) {
	ctx := context.Background()
	tokens := &memTokens{}
	newer := Token{AccessToken: "newer", RefreshToken: "rt-2", Scope: Scope, Expiry: time.Now().Add(time.Hour)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			tokens.Save(ctx, newer)
			fmt.Fprint(w, `{"access_token":"refreshed","expires_in":3600,"token_type":"Bearer"}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer newer" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"items":[]}`)
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	secret := fmt.Sprintf(`{"installed":{"client_id":"cid","client_secret":"cs","token_uri":"%s/token"}}`, srv.URL)
	os.WriteFile(filepath.Join(dir, "client.json"), []byte(secret), 0o600)
	tokens.Save(ctx, Token{AccessToken: "old", RefreshToken: "rt-1", Expiry: time.Now().Add(-time.Hour)})
	g := &Google{SecretPath: filepath.Join(dir, "client.json"), Tokens: tokens, HTTP: srv.Client(), APIBase: srv.URL}

	if _, err := g.Events(ctx, "primary", time.Now(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if saved, _ := tokens.Load(ctx); saved.RefreshToken != "rt-2" || !g.CanWrite(ctx) {
		t.Fatalf("refresh overwrote the token saved meanwhile: %+v", saved)
	}
}

func writeGoogle(t *testing.T, scope string, h http.HandlerFunc) *Google {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "client.json"), []byte(`{"installed":{"client_id":"a","client_secret":"b"}}`), 0o600)
	tokens := &memTokens{}
	tokens.Save(context.Background(), Token{AccessToken: "fresh", RefreshToken: "rt", Scope: scope, Expiry: time.Now().Add(time.Hour)})
	return &Google{SecretPath: filepath.Join(dir, "client.json"), Tokens: tokens, HTTP: srv.Client(), APIBase: srv.URL}
}

func TestGoogleWriteEvents(t *testing.T) {
	var got []string
	g := writeGoogle(t, Scope, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery+" "+string(body))
		switch {
		case r.Method == "DELETE" && strings.HasSuffix(r.URL.Path, "/gone"):
			w.WriteHeader(http.StatusGone)
		case r.Method == "DELETE":
			w.WriteHeader(http.StatusNoContent)
		default:
			fmt.Fprint(w, `{"id":"evt1","summary":"Rapat","organizer":{"self":true},"hangoutLink":"https://meet","start":{"dateTime":"2026-12-10T14:00:00+07:00"},"end":{"dateTime":"2026-12-10T15:00:00+07:00"}}`)
		}
	})
	ctx := context.Background()
	start := time.Date(2026, 12, 10, 14, 0, 0, 0, time.Local)

	ev, err := g.CreateEvent(ctx, "primary", EventWrite{Title: "Rapat", Start: start, End: start.Add(time.Hour), Meet: true})
	if err != nil || ev.ID != "evt1" || !ev.Editable || !ev.Meet {
		t.Fatalf("create: %+v %v", ev, err)
	}
	if _, err := g.UpdateEvent(ctx, "primary", "abc_20261210T070000Z", EventWrite{Title: "Libur", Start: start, End: start.AddDate(0, 0, 1), AllDay: true}); err != nil {
		t.Fatal(err)
	}
	if err := g.DeleteEvent(ctx, "primary", "evt1"); err != nil {
		t.Fatal(err)
	}
	if err := g.DeleteEvent(ctx, "primary", "gone"); err != nil {
		t.Fatalf("deleting an already removed event should succeed: %v", err)
	}

	checks := []struct {
		i    int
		want []string
	}{
		{0, []string{"POST /calendars/primary/events?conferenceDataVersion=1", `"createRequest"`, `"hangoutsMeet"`, `"dateTime":"` + start.Format(time.RFC3339) + `"`, `"summary":"Rapat"`}},
		{1, []string{"PATCH /calendars/primary/events/abc_20261210T070000Z?", `"date":"2026-12-10"`, `"dateTime":null`, `"end":{"date":"2026-12-11"`}},
		{2, []string{"DELETE /calendars/primary/events/evt1"}},
	}
	for _, c := range checks {
		for _, w := range c.want {
			if !strings.Contains(got[c.i], w) {
				t.Errorf("request %d = %s\nmissing %s", c.i, got[c.i], w)
			}
		}
	}
	if strings.Contains(got[1], "conferenceData") {
		t.Errorf("update without meet must not touch conferenceData: %s", got[1])
	}
}

func TestGoogleWriteErrors(t *testing.T) {
	cases := map[int]error{http.StatusForbidden: ErrForbidden, http.StatusNotFound: ErrEventNotFound}
	for status, want := range cases {
		g := writeGoogle(t, Scope, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			fmt.Fprint(w, `{"error":{"errors":[{"reason":"forbidden"}]}}`)
		})
		if _, err := g.UpdateEvent(context.Background(), "primary", "x", EventWrite{Title: "a", Start: time.Now(), End: time.Now().Add(time.Hour)}); !errors.Is(err, want) {
			t.Errorf("status %d: err = %v, want %v", status, err, want)
		}
	}
	g := writeGoogle(t, Scope+".readonly", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"error":{"details":[{"reason":"ACCESS_TOKEN_SCOPE_INSUFFICIENT"}]}}`)
	})
	if _, err := g.CreateEvent(context.Background(), "primary", EventWrite{Title: "a", Start: time.Now(), End: time.Now().Add(time.Hour)}); !errors.Is(err, ErrNeedsWriteScope) {
		t.Fatalf("readonly token err = %v", err)
	}
	if g.CanWrite(context.Background()) {
		t.Fatal("readonly scope must not be writable")
	}
	if !writeGoogle(t, "openid "+Scope, nil).CanWrite(context.Background()) {
		t.Fatal("write scope should be writable")
	}
}

func TestEventInputValidation(t *testing.T) {
	ok := EventInput{Title: "  Rapat   tim ", Date: "2026-12-10", Time: "14:30", Minutes: 90}
	w, err := ok.toWrite()
	if err != nil || w.Title != "Rapat tim" || w.Start.Hour() != 14 || w.End.Sub(w.Start) != 90*time.Minute {
		t.Fatalf("valid input: %+v %v", w, err)
	}
	day, err := EventInput{Title: "Cuti", Date: "2026-12-24", AllDay: true}.toWrite()
	if err != nil || !day.AllDay || day.End.Format("2006-01-02") != "2026-12-25" {
		t.Fatalf("all-day: %+v %v", day, err)
	}
	bad := []EventInput{
		{Title: "", Date: "2026-12-10", Time: "14:00", Minutes: 30},
		{Title: strings.Repeat("x", 201), Date: "2026-12-10", Time: "14:00", Minutes: 30},
		{Title: "a", Date: "10-12-2026", Time: "14:00", Minutes: 30},
		{Title: "a", Date: "2026-12-10", Time: "25:00", Minutes: 30},
		{Title: "a", Date: "2026-12-10", Time: "14:00", Minutes: 2},
		{Title: "a", Date: "2026-12-10", Time: "14:00", Minutes: 2000},
	}
	for _, in := range bad {
		if _, err := in.toWrite(); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%+v: err = %v", in, err)
		}
	}
}

type fakeWriter struct {
	created []EventWrite
	err     error
}

func (f *fakeWriter) CanWrite(context.Context) bool { return true }
func (f *fakeWriter) CreateEvent(_ context.Context, _ string, w EventWrite) (Event, error) {
	f.created = append(f.created, w)
	return Event{ID: "new", Title: w.Title, Start: w.Start, End: w.End}, f.err
}
func (f *fakeWriter) UpdateEvent(_ context.Context, _, id string, w EventWrite) (Event, error) {
	return Event{ID: id, Title: w.Title}, f.err
}
func (f *fakeWriter) DeleteEvent(context.Context, string, string) error { return f.err }

func TestServiceWritesInvalidateEventsButKeepHolidays(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)
	src := &fakeSource{}
	w := &fakeWriter{}
	s := NewService(src, w, "primary", "holidays", 5*time.Minute, func() time.Time { return now }, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if v := s.Month(context.Background(), 2026, time.December); !v.CanWrite {
		t.Fatal("canWrite should come from the writer")
	}
	before := src.calls
	if _, err := s.Create(context.Background(), EventInput{Title: "Rapat", Date: "2026-12-10", Time: "14:00", Minutes: 60}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(context.Background(), EventInput{Title: "", Date: "2026-12-10", Time: "14:00", Minutes: 60}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid create err = %v", err)
	}
	s.Month(context.Background(), 2026, time.December)
	if got := src.calls - before; got != 2 {
		t.Fatalf("after a write, month and upcoming should refetch (2 calls) but holidays stay cached; got %d calls", got)
	}
	if len(w.created) != 1 {
		t.Fatalf("writer called %d times", len(w.created))
	}
}
