package calendar

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

const (
	Scope          = "https://www.googleapis.com/auth/calendar.events"
	defaultAPIBase = "https://www.googleapis.com/calendar/v3"
	maxPages       = 5
)

var (
	ErrNotConfigured   = errors.New("google oauth client not configured")
	ErrNotConnected    = errors.New("google calendar not connected")
	ErrNeedsWriteScope = errors.New("google token has no write permission, run `make auth` in ~/Work/Codebase/desk")
	ErrForbidden       = errors.New("google refused to change this event")
	ErrEventNotFound   = errors.New("event not found")
)

type ClientSecret struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	AuthURI      string `json:"auth_uri"`
	TokenURI     string `json:"token_uri"`
}

func LoadClientSecret(path string) (ClientSecret, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return ClientSecret{}, ErrNotConfigured
	}
	if err != nil {
		return ClientSecret{}, fmt.Errorf("read client secret: %w", err)
	}
	var raw struct {
		Installed *ClientSecret `json:"installed"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return ClientSecret{}, fmt.Errorf("parse client secret: %w", err)
	}
	if raw.Installed == nil {
		return ClientSecret{}, fmt.Errorf("%s is not a Desktop app OAuth client (missing \"installed\")", filepath.Base(path))
	}
	c := *raw.Installed
	if c.ClientID == "" || c.ClientSecret == "" {
		return ClientSecret{}, fmt.Errorf("client secret is missing client_id or client_secret")
	}
	if c.AuthURI == "" {
		c.AuthURI = "https://accounts.google.com/o/oauth2/auth"
	}
	if c.TokenURI == "" {
		c.TokenURI = "https://oauth2.googleapis.com/token"
	}
	return c, nil
}

type Token struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	TokenType    string    `json:"token_type"`
	Scope        string    `json:"scope,omitempty"`
	Expiry       time.Time `json:"expiry"`
}

// TokenStore keeps the OAuth token; Load returns ErrNotConnected when there is none.
type TokenStore interface {
	Load(ctx context.Context) (Token, error)
	Save(ctx context.Context, t Token) error
}

type DBStore struct{}

const tokenID = 1

func (DBStore) Load(ctx context.Context) (Token, error) {
	row, err := model.Find[models.GoogleToken](ctx, tokenID)
	if db.IsNotFound(err) {
		return Token{}, ErrNotConnected
	}
	if err != nil {
		return Token{}, fmt.Errorf("load google token: %w", err)
	}
	t := Token{AccessToken: row.AccessToken, RefreshToken: row.RefreshToken, TokenType: row.TokenType, Scope: row.Scope}
	if row.Expiry != nil {
		t.Expiry = *row.Expiry
	}
	return t, nil
}

func (DBStore) Save(ctx context.Context, t Token) error {
	row := models.GoogleToken{ID: tokenID, AccessToken: t.AccessToken, RefreshToken: t.RefreshToken, TokenType: t.TokenType, Scope: t.Scope}
	if !t.Expiry.IsZero() {
		row.Expiry = &t.Expiry
	}
	if _, err := model.Upsert(ctx, []models.GoogleToken{row}, []string{"id"}); err != nil {
		return fmt.Errorf("save google token: %w", err)
	}
	return nil
}

type Event struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Start       time.Time `json:"start"`
	End         time.Time `json:"end"`
	AllDay      bool      `json:"allDay"`
	Meet        bool      `json:"meet"`
	Editable    bool      `json:"editable"`
	Description string    `json:"-"`
}

type Google struct {
	SecretPath string
	Tokens     TokenStore
	HTTP       *http.Client
	APIBase    string
	Now        func() time.Time

	mu sync.Mutex
}

func (g *Google) Events(ctx context.Context, calendarID string, from, to time.Time) ([]Event, error) {
	var events []Event
	pageToken := ""
	for range maxPages {
		q := url.Values{
			"timeMin":      {from.Format(time.RFC3339)},
			"timeMax":      {to.Format(time.RFC3339)},
			"singleEvents": {"true"},
			"orderBy":      {"startTime"},
			"maxResults":   {"250"},
		}
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}
		body, status, err := g.do(ctx, http.MethodGet, g.eventsURL(calendarID, "", q), nil)
		if err != nil {
			return nil, fmt.Errorf("fetch events: %w", err)
		}
		if status != http.StatusOK {
			return nil, googleError("fetch events", status, body)
		}
		var page struct {
			Items         []apiEvent `json:"items"`
			NextPageToken string     `json:"nextPageToken"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, fmt.Errorf("parse events: %w", err)
		}
		for _, it := range page.Items {
			if ev, ok := it.toEvent(); ok {
				events = append(events, ev)
			}
		}
		if page.NextPageToken == "" {
			return events, nil
		}
		pageToken = page.NextPageToken
	}
	return events, nil
}

type EventWrite struct {
	Title  string
	Start  time.Time
	End    time.Time
	AllDay bool
	Meet   bool
}

func (g *Google) CreateEvent(ctx context.Context, calendarID string, w EventWrite) (Event, error) {
	return g.writeEvent(ctx, http.MethodPost, calendarID, "", w)
}

func (g *Google) UpdateEvent(ctx context.Context, calendarID, eventID string, w EventWrite) (Event, error) {
	return g.writeEvent(ctx, http.MethodPatch, calendarID, eventID, w)
}

func (g *Google) DeleteEvent(ctx context.Context, calendarID, eventID string) error {
	body, status, err := g.do(ctx, http.MethodDelete, g.eventsURL(calendarID, eventID, nil), nil)
	if err != nil {
		return fmt.Errorf("delete event: %w", err)
	}
	if status == http.StatusOK || status == http.StatusNoContent || status == http.StatusGone {
		return nil
	}
	return googleError("delete event", status, body)
}

func (g *Google) writeEvent(ctx context.Context, method, calendarID, eventID string, w EventWrite) (Event, error) {
	q := url.Values{}
	payload := map[string]any{"summary": w.Title}
	if w.AllDay {
		payload["start"] = map[string]any{"date": w.Start.Format("2006-01-02"), "dateTime": nil}
		payload["end"] = map[string]any{"date": w.End.Format("2006-01-02"), "dateTime": nil}
	} else {
		payload["start"] = map[string]any{"dateTime": w.Start.Format(time.RFC3339), "date": nil}
		payload["end"] = map[string]any{"dateTime": w.End.Format(time.RFC3339), "date": nil}
	}
	if w.Meet {
		requestID, err := randomString(12)
		if err != nil {
			return Event{}, err
		}
		payload["conferenceData"] = map[string]any{
			"createRequest": map[string]any{"requestId": requestID, "conferenceSolutionKey": map[string]string{"type": "hangoutsMeet"}},
		}
		q.Set("conferenceDataVersion", "1")
	}

	body, status, err := g.do(ctx, method, g.eventsURL(calendarID, eventID, q), payload)
	if err != nil {
		return Event{}, fmt.Errorf("write event: %w", err)
	}
	if status != http.StatusOK {
		return Event{}, googleError("write event", status, body)
	}
	var it apiEvent
	if err := json.Unmarshal(body, &it); err != nil {
		return Event{}, fmt.Errorf("parse written event: %w", err)
	}
	ev, ok := it.toEvent()
	if !ok {
		return Event{}, errors.New("google returned an unreadable event")
	}
	return ev, nil
}

func (g *Google) CanWrite(ctx context.Context) bool {
	tok, err := g.Tokens.Load(ctx)
	if err != nil {
		return false
	}
	for _, s := range strings.Fields(tok.Scope) {
		if s == Scope || s == "https://www.googleapis.com/auth/calendar" {
			return true
		}
	}
	return false
}

func (g *Google) eventsURL(calendarID, eventID string, q url.Values) string {
	base := g.APIBase
	if base == "" {
		base = defaultAPIBase
	}
	u := fmt.Sprintf("%s/calendars/%s/events", base, url.PathEscape(calendarID))
	if eventID != "" {
		u += "/" + url.PathEscape(eventID)
	}
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

func (g *Google) do(ctx context.Context, method, u string, payload any) ([]byte, int, error) {
	var data []byte
	if payload != nil {
		var err error
		if data, err = json.Marshal(payload); err != nil {
			return nil, 0, fmt.Errorf("encode request: %w", err)
		}
	}
	for attempt := 0; attempt < 2; attempt++ {
		access, err := g.accessToken(ctx, attempt > 0)
		if err != nil {
			return nil, 0, err
		}
		var reqBody io.Reader = http.NoBody
		if data != nil {
			reqBody = bytes.NewReader(data)
		}
		req, err := http.NewRequestWithContext(ctx, method, u, reqBody)
		if err != nil {
			return nil, 0, fmt.Errorf("build request: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+access)
		if data != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := g.client().Do(req)
		if err != nil {
			return nil, 0, err
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if err != nil {
			return nil, 0, fmt.Errorf("read response: %w", err)
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			continue
		}
		return body, resp.StatusCode, nil
	}
	return nil, 0, ErrNotConnected
}

func googleError(op string, status int, body []byte) error {
	switch {
	case status == http.StatusForbidden && (bytes.Contains(body, []byte("insufficientPermissions")) || bytes.Contains(body, []byte("ACCESS_TOKEN_SCOPE_INSUFFICIENT"))):
		return ErrNeedsWriteScope
	case status == http.StatusForbidden:
		return ErrForbidden
	case status == http.StatusNotFound || status == http.StatusGone:
		return ErrEventNotFound
	}
	return fmt.Errorf("%s: google returned %d", op, status)
}

type apiWhen struct {
	DateTime string `json:"dateTime"`
	Date     string `json:"date"`
}

func (w apiWhen) parse() (time.Time, bool, error) {
	if w.DateTime != "" {
		t, err := time.Parse(time.RFC3339, w.DateTime)
		return t.In(time.Local), false, err
	}
	t, err := time.ParseInLocation("2006-01-02", w.Date, time.Local)
	return t, true, err
}

type apiEvent struct {
	ID              string          `json:"id"`
	Status          string          `json:"status"`
	Summary         string          `json:"summary"`
	Description     string          `json:"description"`
	EventType       string          `json:"eventType"`
	HangoutLink     string          `json:"hangoutLink"`
	ConferenceData  json.RawMessage `json:"conferenceData"`
	GuestsCanModify bool            `json:"guestsCanModify"`
	Organizer       struct {
		Self bool `json:"self"`
	} `json:"organizer"`
	Start apiWhen `json:"start"`
	End   apiWhen `json:"end"`
}

func (it apiEvent) toEvent() (Event, bool) {
	if it.Status == "cancelled" || it.EventType == "workingLocation" {
		return Event{}, false
	}
	start, allDay, err := it.Start.parse()
	if err != nil {
		return Event{}, false
	}
	end, _, err := it.End.parse()
	if err != nil || !end.After(start) {
		end = start.Add(time.Hour)
	}
	title := strings.TrimSpace(it.Summary)
	if title == "" {
		title = "(No title)"
	}
	return Event{
		ID:          it.ID,
		Title:       title,
		Start:       start,
		End:         end,
		AllDay:      allDay,
		Meet:        it.HangoutLink != "" || len(it.ConferenceData) > 0,
		Editable:    it.Organizer.Self || it.GuestsCanModify,
		Description: it.Description,
	}, true
}

// NOTE: the token is read from Tokens on every call and never kept, so a `make auth` run in another
// process takes effect at once.
func (g *Google) accessToken(ctx context.Context, forceRefresh bool) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if _, err := os.Stat(g.SecretPath); errors.Is(err, fs.ErrNotExist) {
		return "", ErrNotConfigured
	}
	tok, err := g.Tokens.Load(ctx)
	if err != nil {
		return "", err
	}
	if !forceRefresh && tok.AccessToken != "" && g.now().Add(time.Minute).Before(tok.Expiry) {
		return tok.AccessToken, nil
	}
	if tok.RefreshToken == "" {
		return "", ErrNotConnected
	}

	secret, err := LoadClientSecret(g.SecretPath)
	if err != nil {
		return "", err
	}
	fresh, err := requestToken(ctx, g.client(), secret.TokenURI, url.Values{
		"client_id":     {secret.ClientID},
		"client_secret": {secret.ClientSecret},
		"refresh_token": {tok.RefreshToken},
		"grant_type":    {"refresh_token"},
	}, g.now())
	if err != nil {
		return "", err
	}
	if fresh.RefreshToken == "" {
		fresh.RefreshToken = tok.RefreshToken
	}
	if fresh.Scope == "" {
		fresh.Scope = tok.Scope
	}
	// NOTE: `make auth` may have saved a new grant while Google answered; keep that one.
	if cur, err := g.Tokens.Load(ctx); err == nil && (cur.RefreshToken != tok.RefreshToken || cur.Scope != tok.Scope) {
		return cur.AccessToken, nil
	}
	if err := g.Tokens.Save(ctx, fresh); err != nil {
		return "", fmt.Errorf("persist refreshed token: %w", err)
	}
	return fresh.AccessToken, nil
}

func (g *Google) client() *http.Client {
	if g.HTTP != nil {
		return g.HTTP
	}
	return &http.Client{Timeout: 20 * time.Second}
}

func (g *Google) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

func requestToken(ctx context.Context, hc *http.Client, tokenURI string, form url.Values, now time.Time) (Token, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURI, strings.NewReader(form.Encode()))
	if err != nil {
		return Token{}, fmt.Errorf("build token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := hc.Do(req)
	if err != nil {
		return Token{}, fmt.Errorf("token request: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Token{}, fmt.Errorf("read token response: %w", err)
	}

	var r struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		TokenType    string `json:"token_type"`
		Scope        string `json:"scope"`
		ExpiresIn    int    `json:"expires_in"`
		Error        string `json:"error"`
	}
	_ = json.Unmarshal(body, &r)
	if resp.StatusCode != http.StatusOK {
		if r.Error == "invalid_grant" {
			return Token{}, fmt.Errorf("%w: refresh token expired or revoked, run `make auth` in ~/Work/Codebase/desk", ErrNotConnected)
		}
		return Token{}, fmt.Errorf("token endpoint returned %d (%s)", resp.StatusCode, r.Error)
	}
	if r.AccessToken == "" {
		return Token{}, fmt.Errorf("token endpoint returned no access token")
	}
	return Token{
		AccessToken:  r.AccessToken,
		RefreshToken: r.RefreshToken,
		TokenType:    r.TokenType,
		Scope:        r.Scope,
		Expiry:       now.Add(time.Duration(r.ExpiresIn) * time.Second),
	}, nil
}

func Authorize(ctx context.Context, secret ClientSecret, tokens TokenStore, openURL func(string) error, out io.Writer) error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen for oauth callback: %w", err)
	}
	redirect := fmt.Sprintf("http://127.0.0.1:%d/callback", ln.Addr().(*net.TCPAddr).Port)
	state, err := randomString(24)
	if err != nil {
		return err
	}
	verifier, err := randomString(64)
	if err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(verifier))

	authURL := secret.AuthURI + "?" + url.Values{
		"client_id":             {secret.ClientID},
		"redirect_uri":          {redirect},
		"response_type":         {"code"},
		"scope":                 {Scope},
		"state":                 {state},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
		"access_type":           {"offline"},
		"prompt":                {"consent"},
	}.Encode()

	type result struct {
		code string
		err  error
	}
	done := make(chan result, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var res result
		switch {
		case q.Get("state") != state:
			res.err = errors.New("oauth state mismatch")
		case q.Get("error") != "":
			res.err = fmt.Errorf("google denied access: %s", q.Get("error"))
		case q.Get("code") == "":
			res.err = errors.New("oauth callback without code")
		default:
			res.code = q.Get("code")
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if res.err != nil {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, "<p>deskd: authorization failed. Check the terminal.</p>")
		} else {
			fmt.Fprint(w, "<p>deskd is connected to Google Calendar. You can close this tab.</p>")
		}
		select {
		case done <- res:
		default:
		}
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go srv.Serve(ln)
	defer srv.Close()

	fmt.Fprintf(out, "Opening Google sign-in in your browser.\nIf it does not open, visit:\n\n%s\n\n", authURL)
	if err := openURL(authURL); err != nil {
		fmt.Fprintf(out, "Could not open the browser automatically: %v\n", err)
	}

	var res result
	select {
	case res = <-done:
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(5 * time.Minute):
		return errors.New("timed out waiting for google sign-in")
	}
	if res.err != nil {
		return res.err
	}

	tok, err := requestToken(ctx, &http.Client{Timeout: 20 * time.Second}, secret.TokenURI, url.Values{
		"code":          {res.code},
		"client_id":     {secret.ClientID},
		"client_secret": {secret.ClientSecret},
		"redirect_uri":  {redirect},
		"grant_type":    {"authorization_code"},
		"code_verifier": {verifier},
	}, time.Now())
	if err != nil {
		return err
	}
	if tok.RefreshToken == "" {
		return errors.New("google returned no refresh token; remove deskd at https://myaccount.google.com/permissions and run `make auth` again")
	}
	return tokens.Save(ctx, tok)
}

func randomString(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate random string: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
