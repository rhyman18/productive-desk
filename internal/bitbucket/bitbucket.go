package bitbucket

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"go.laravel.com/httpclient"
)

const (
	apiBase        = "https://api.bitbucket.org/2.0"
	webBase        = "https://bitbucket.org/"
	refreshTimeout = 2 * time.Minute
	closedFor      = 7 * 24 * time.Hour

	pullRequestFields = "values.id,values.title,values.state,values.draft,values.links.html.href,values.author.display_name," +
		"values.source.commit.hash,values.destination.repository.full_name," +
		"values.participants.role,values.participants.approved,values.participants.state,values.participants.user.uuid"
)

// The codes the page turns into messages.
const (
	ErrorNotConfigured   = "not_configured"
	ErrorInvalidSettings = "invalid_settings"
	ErrorRejected        = "rejected"
	ErrorUnavailable     = "unavailable"
)

var (
	ErrNotFound      = errors.New("pull request not found")
	ErrNotConfigured = errors.New("bitbucket.json not found")

	errInvalidSettings = errors.New("invalid bitbucket.json")
	slugPattern        = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
)

type Settings struct {
	Email     string   `json:"email"`
	Token     string   `json:"token"`
	Workspace string   `json:"workspace"`
	Repos     []string `json:"repos"`
}

func LoadSettings(path string) (Settings, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Settings{}, ErrNotConfigured
	}
	if err != nil {
		return Settings{}, fmt.Errorf("read bitbucket settings: %w", err)
	}
	var s Settings
	if err := json.Unmarshal(data, &s); err != nil {
		return Settings{}, fmt.Errorf("%w: %w", errInvalidSettings, err)
	}
	if !strings.Contains(s.Email, "@") || s.Token == "" {
		return Settings{}, fmt.Errorf("%w: email and token are required", errInvalidSettings)
	}
	if !slugPattern.MatchString(s.Workspace) {
		return Settings{}, fmt.Errorf("%w: workspace must be the name in the bitbucket.org address", errInvalidSettings)
	}
	for _, repo := range s.Repos {
		if !slugPattern.MatchString(repo) {
			return Settings{}, fmt.Errorf("%w: repo %q must be the name in the bitbucket.org address", errInvalidSettings, repo)
		}
	}
	return s, nil
}

type PullRequest struct {
	Repo             string `json:"repo"`
	ID               int    `json:"id"`
	Title            string `json:"title"`
	Author           string `json:"author"`
	State            string `json:"state"`
	Draft            bool   `json:"draft"`
	Review           bool   `json:"review"`
	NeedsYou         bool   `json:"needsYou"`
	Approvals        int    `json:"approvals"`
	Reviewers        int    `json:"reviewers"`
	ChangesRequested bool   `json:"changesRequested"`
	Conflict         bool   `json:"conflict"`
	PipelineFailed   bool   `json:"pipelineFailed"`
	Unchecked        bool   `json:"unchecked"`

	url    string
	commit string
}

type Snapshot struct {
	Error        string        `json:"error,omitempty"`
	MissingRepos []string      `json:"missingRepos,omitempty"`
	PullRequests []PullRequest `json:"pullRequests"`
	UpdatedAt    *time.Time    `json:"updatedAt"`
}

type Launcher interface {
	Open(ctx context.Context, args ...string) error
}

type Service struct {
	settingsPath string
	launcher     Launcher
	log          *slog.Logger
	now          func() time.Time

	mu   sync.RWMutex
	snap Snapshot
}

func New(settingsPath string, l Launcher, now func() time.Time, log *slog.Logger) *Service {
	return &Service{settingsPath: settingsPath, launcher: l, log: log, now: now, snap: Snapshot{PullRequests: []PullRequest{}}}
}

func (s *Service) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snap
}

// NOTE: a failed refresh keeps the last list and only adds the error, so a short outage never
// empties the card. The settings are read every time, so a new token works without a restart.
func (s *Service) Refresh(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, refreshTimeout)
	defer cancel()
	next, err := s.fetch(ctx)

	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		if s.snap.UpdatedAt == nil || s.snap.Error != "" || len(s.snap.PullRequests) != len(next.PullRequests) {
			s.log.Info("pull requests", "count", len(next.PullRequests), "missing_repos", len(next.MissingRepos))
		}
		s.snap = next
		return
	}
	code := errorCode(err)
	if code == ErrorNotConfigured {
		s.snap = Snapshot{Error: code, PullRequests: []PullRequest{}}
		return
	}
	if code != s.snap.Error {
		s.log.Warn("pull requests unavailable", "err", err)
	}
	s.snap.Error = code
}

func (s *Service) Open(ctx context.Context, repo string, id int) error {
	for _, pr := range s.Snapshot().PullRequests {
		if pr.Repo == repo && pr.ID == id && strings.HasPrefix(pr.url, webBase) {
			s.log.Info("open pull request", "repo", repo, "id", id)
			return s.launcher.Open(ctx, pr.url)
		}
	}
	return ErrNotFound
}

func (s *Service) fetch(ctx context.Context) (Snapshot, error) {
	settings, err := LoadSettings(s.settingsPath)
	if err != nil {
		return Snapshot{}, err
	}
	client := httpclient.BaseURL(apiBase).BasicAuth(settings.Email, settings.Token).AcceptJSON().Timeout(15 * time.Second)

	me, err := client.GetJSON[account](ctx, "/user")
	if err != nil {
		return Snapshot{}, fmt.Errorf("read bitbucket user: %w", err)
	}

	const ownPath = "/workspaces/{workspace}/pullrequests/{user}"
	mine := client.URLParameters("workspace", settings.Workspace, "user", me.UUID)
	own, err := list(ctx, mine.QueryParam("state", "OPEN"), ownPath)
	if err != nil {
		return Snapshot{}, fmt.Errorf("list own pull requests: %w", err)
	}
	closed, err := list(ctx, mine.Query(url.Values{"state": {"MERGED", "DECLINED"}, "sort": {"-closed_on"},
		"q": {"closed_on >= " + s.now().Add(-closedFor).UTC().Format(time.RFC3339)}}), ownPath)
	if err != nil {
		return Snapshot{}, fmt.Errorf("list own closed pull requests: %w", err)
	}
	snap := Snapshot{PullRequests: []PullRequest{}}
	for _, it := range own {
		snap.PullRequests = append(snap.PullRequests, it.toPullRequest())
	}

	reviewing := client.QueryParam("state", "OPEN").QueryParam("q", fmt.Sprintf(`state="OPEN" AND reviewers.uuid=%q`, me.UUID))
	for _, repo := range settings.Repos {
		items, err := list(ctx, reviewing.URLParameters("workspace", settings.Workspace, "repo", repo),
			"/repositories/{workspace}/{repo}/pullrequests")
		if status(err) == http.StatusNotFound {
			snap.MissingRepos = append(snap.MissingRepos, repo)
			continue
		}
		if err != nil {
			return Snapshot{}, fmt.Errorf("list pull requests to review: %w", err)
		}
		for _, it := range items {
			if it.waitsFor(me.UUID) {
				pr := it.toPullRequest()
				pr.Review = true
				snap.PullRequests = append(snap.PullRequests, pr)
			}
		}
	}

	for i := range snap.PullRequests {
		pr := &snap.PullRequests[i]
		if err := addChecks(ctx, client.URLParameters("workspace", settings.Workspace, "repo", pr.Repo, "id", pr.ID), pr); err != nil {
			s.log.Debug("pull request checks unavailable", "repo", pr.Repo, "id", pr.ID, "err", err)
			pr.Unchecked = true
		}
		pr.NeedsYou = pr.Review || pr.ChangesRequested || pr.Conflict || pr.PipelineFailed
	}
	slices.SortStableFunc(snap.PullRequests, func(a, b PullRequest) int { return cmp.Compare(rank(a), rank(b)) })
	for _, it := range closed {
		snap.PullRequests = append(snap.PullRequests, it.toPullRequest())
	}
	now := s.now()
	snap.UpdatedAt = &now
	return snap, nil
}

// shortcut: reads the first 50 pull requests per list, follow "next" when a list grows past that.
func list(ctx context.Context, client *httpclient.Client, path string) ([]apiPullRequest, error) {
	page, err := client.QueryParam("pagelen", "50").QueryParam("fields", pullRequestFields).
		GetJSON[page[apiPullRequest]](ctx, path)
	return page.Values, err
}

func addChecks(ctx context.Context, client *httpclient.Client, pr *PullRequest) error {
	const path = "/repositories/{workspace}/{repo}/pullrequests/{id}"
	merge, err := client.QueryParam("q", `check.kind!="maximum_commits_behind"`).GetJSON[page[mergeCheck]](ctx, path+"/mergeability/checks")
	if err != nil {
		return err
	}
	builds, err := client.QueryParam("pagelen", "50").GetJSON[page[buildStatus]](ctx, path+"/statuses")
	if err != nil {
		return err
	}
	for _, c := range merge.Values {
		if c.Type == "git_mergeability_check" {
			pr.Conflict = c.Reason == "conflicts"
			pr.Unchecked = c.Status == "UNKNOWN"
		}
	}
	// NOTE: a pull request gives a short commit hash and a status links to the full one.
	pr.PipelineFailed = pr.commit != "" && slices.ContainsFunc(builds.Values, func(b buildStatus) bool {
		return b.State == "FAILED" && strings.Contains(b.Links.Commit.Href, "/commit/"+pr.commit)
	})
	return nil
}

func rank(pr PullRequest) int {
	switch {
	case pr.Review:
		return 0
	case pr.NeedsYou:
		return 1
	default:
		return 2
	}
}

func errorCode(err error) string {
	switch {
	case errors.Is(err, ErrNotConfigured):
		return ErrorNotConfigured
	case errors.Is(err, errInvalidSettings):
		return ErrorInvalidSettings
	case status(err) == http.StatusUnauthorized, status(err) == http.StatusForbidden:
		return ErrorRejected
	default:
		return ErrorUnavailable
	}
}

func status(err error) int {
	var se *httpclient.StatusError
	if errors.As(err, &se) {
		return se.Response.Status
	}
	return 0
}

type page[T any] struct {
	Values []T `json:"values"`
}

type link struct {
	Href string `json:"href"`
}

type account struct {
	UUID        string `json:"uuid"`
	DisplayName string `json:"display_name"`
}

type apiPullRequest struct {
	ID     int     `json:"id"`
	Title  string  `json:"title"`
	State  string  `json:"state"`
	Draft  bool    `json:"draft"`
	Author account `json:"author"`
	Links  struct {
		HTML link `json:"html"`
	} `json:"links"`
	Source struct {
		Commit struct {
			Hash string `json:"hash"`
		} `json:"commit"`
	} `json:"source"`
	Destination struct {
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
	} `json:"destination"`
	Participants []struct {
		Role     string  `json:"role"`
		Approved bool    `json:"approved"`
		State    string  `json:"state"`
		User     account `json:"user"`
	} `json:"participants"`
}

func (it apiPullRequest) toPullRequest() PullRequest {
	_, repo, _ := strings.Cut(it.Destination.Repository.FullName, "/")
	pr := PullRequest{
		Repo:   repo,
		ID:     it.ID,
		Title:  it.Title,
		Author: it.Author.DisplayName,
		State:  it.State,
		Draft:  it.Draft,
		url:    it.Links.HTML.Href,
		commit: it.Source.Commit.Hash,
	}
	for _, p := range it.Participants {
		if p.Role == "REVIEWER" {
			pr.Reviewers++
			if p.Approved {
				pr.Approvals++
			}
		}
		if p.State == "changes_requested" {
			pr.ChangesRequested = true
		}
	}
	return pr
}

func (it apiPullRequest) waitsFor(uuid string) bool {
	if it.Draft {
		return false
	}
	for _, p := range it.Participants {
		if p.User.UUID == uuid && (p.Approved || p.State != "") {
			return false
		}
	}
	return true
}

type mergeCheck struct {
	Type   string `json:"type"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

type buildStatus struct {
	State string `json:"state"`
	Links struct {
		Commit link `json:"commit"`
	} `json:"links"`
}
