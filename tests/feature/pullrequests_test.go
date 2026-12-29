package feature_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	"app/internal/bitbucket"
	"app/services"
	"app/tests"
)

func writeDeskFile(t *testing.T, client *laraveltest.Client, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(services.From(client.Context()).Dir, name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func pullRequests(t *testing.T, client *laraveltest.Client) bitbucket.Snapshot {
	t.Helper()
	if err := client.Tick("pullrequests"); err != nil {
		t.Fatal(err)
	}
	var st struct {
		PullRequests bitbucket.Snapshot `json:"pullRequests"`
	}
	res := tests.Do(client, "GET", "/api/state", "", nil).AssertOK()
	if err := json.Unmarshal([]byte(res.Body), &st); err != nil {
		t.Fatal(err)
	}
	return st.PullRequests
}

const bitbucketSettings = `{"email":"dev@example.com","token":"secret-token","workspace":"acme","repos":["web","gone"]}`

func prJSON(repo, id, title, commit, participants string) string {
	return `{"id":` + id + `,"title":"` + title + `","state":"OPEN","author":{"display_name":"Sam Lee"},` +
		`"links":{"html":{"href":"https://bitbucket.org/acme/` + repo + `/pull-requests/` + id + `"}},` +
		`"source":{"commit":{"hash":"` + commit + `"}},"destination":{"repository":{"full_name":"acme/` + repo + `"}},` +
		`"participants":[` + participants + `]}`
}

func TestPullRequestsShowWhatNeedsTheUser(t *testing.T) {
	client := tests.New(t)
	mac := tests.FakeMac(client)
	writeDeskFile(t, client, "bitbucket.json", bitbucketSettings)

	list := func(prs ...string) httpclienttest.Response {
		return httpclienttest.Text(`{"values":[`+strings.Join(prs, ",")+`]}`).WithHeader("Content-Type", "application/json")
	}
	approved := `{"role":"REVIEWER","approved":true,"state":"approved","user":{"uuid":"{other}"}}`
	halfApproved := approved + `,{"role":"REVIEWER","approved":false,"state":null,"user":{"uuid":"{third}"}}` +
		`,{"role":"PARTICIPANT","approved":true,"state":"approved","user":{"uuid":"{visitor}"}}`
	changesRequested := `{"role":"REVIEWER","approved":false,"state":"changes_requested","user":{"uuid":"{other}"}}`
	closedAs := func(state, pr string) string { return strings.Replace(pr, `"OPEN"`, `"`+state+`"`, 1) }
	api := httpclienttest.New(client).
		Respond("api.bitbucket.org/2.0/user", httpclienttest.JSON(map[string]string{"uuid": "{me}"})).
		Respond("*/acme/api/pullrequests/1/statuses*", httpclienttest.Text(`{"values":[
			{"state":"FAILED","links":{"commit":{"href":"https://api.bitbucket.org/2.0/repositories/acme/api/commit/aaa111ffff"}}}]}`)).
		Respond("*/acme/api/pullrequests/2/statuses*", httpclienttest.Text(`{"values":[
			{"state":"FAILED","links":{"commit":{"href":"https://api.bitbucket.org/2.0/repositories/acme/api/commit/oldcommit"}}}]}`)).
		Respond("*/acme/api/pullrequests/4/mergeability/checks*", httpclienttest.Text(`{"values":[
			{"type":"git_mergeability_check","status":"FAILED","reason":"conflicts"}]}`)).
		Respond("*/acme/api/pullrequests/5/mergeability/checks*", httpclienttest.Status(500)).
		Respond("*/mergeability/checks*", list()).
		Respond("*/statuses*", list()).
		Respond("*/workspaces/acme/pullrequests/*state=MERGED&state=DECLINED*", list(
			closedAs("DECLINED", prJSON("api", "9", "Dropped idea", "fff666", changesRequested)),
			closedAs("MERGED", prJSON("api", "3", "Shipped work", "fff777", approved)),
		)).
		Respond("*/workspaces/acme/pullrequests/*state=OPEN*", list(
			prJSON("api", "2", "Approved work", "bbb222", halfApproved),
			prJSON("api", "5", "Checks are down", "eee555", ""),
			prJSON("api", "1", "Red pipeline", "aaa111", ""),
			prJSON("api", "4", "Conflicting work", "ddd444", ""),
		)).
		Respond("*/repositories/acme/web/pullrequests*", list(
			prJSON("web", "7", "Please review", "ccc333", `{"approved":false,"state":null,"user":{"uuid":"{me}"}}`),
			prJSON("web", "8", "Already approved", "ccc334", `{"approved":true,"state":"approved","user":{"uuid":"{me}"}}`),
		)).
		Respond("*/repositories/acme/gone/pullrequests*", httpclienttest.Status(404))

	snap := pullRequests(t, client)
	if snap.Error != "" || snap.UpdatedAt == nil || !slices.Equal(snap.MissingRepos, []string{"gone"}) {
		t.Fatalf("snapshot = %+v", snap)
	}
	titles := make([]string, len(snap.PullRequests))
	for i, pr := range snap.PullRequests {
		titles[i] = pr.Title
	}
	if want := []string{"Please review", "Red pipeline", "Conflicting work", "Approved work", "Checks are down", "Dropped idea", "Shipped work"}; !slices.Equal(titles, want) {
		t.Fatalf("order = %q, want %q", titles, want)
	}
	review, red, conflict, ok, down := snap.PullRequests[0], snap.PullRequests[1], snap.PullRequests[2], snap.PullRequests[3], snap.PullRequests[4]
	if !review.Review || !review.NeedsYou || review.Repo != "web" || review.Author != "Sam Lee" {
		t.Errorf("review = %+v", review)
	}
	if !red.PipelineFailed || !red.NeedsYou || !conflict.Conflict || !conflict.NeedsYou {
		t.Errorf("own pull requests with problems = %+v, %+v", red, conflict)
	}
	if ok.PipelineFailed || ok.NeedsYou || ok.Approvals != 1 || ok.Reviewers != 2 || !down.Unchecked || down.NeedsYou {
		t.Errorf("own pull requests without problems = %+v, %+v", ok, down)
	}

	dropped, shipped := snap.PullRequests[5], snap.PullRequests[6]
	if dropped.State != "DECLINED" || dropped.NeedsYou || shipped.State != "MERGED" || shipped.Approvals != 1 || shipped.Reviewers != 1 {
		t.Errorf("own closed pull requests = %+v, %+v", dropped, shipped)
	}

	api.AssertSent(func(r *httpclienttest.Request) bool {
		return strings.Contains(r.URL, "state=MERGED") && strings.Contains(r.URL, "closed_on+%3E%3D+")
	})
	api.AssertSent(func(r *httpclienttest.Request) bool {
		return strings.Contains(r.URL, "/repositories/acme/web/pullrequests") && strings.Contains(r.URL, "reviewers.uuid") && strings.Contains(r.URL, "state=OPEN") &&
			strings.HasPrefix(r.Header.Get("Authorization"), "Basic ")
	})
	if body := tests.Do(client, "GET", "/api/state", "", nil).Body; strings.Contains(body, "secret-token") || strings.Contains(body, "dev@example.com") {
		t.Fatal("the state must not contain the Bitbucket sign-in")
	}

	tests.Do(client, "POST", "/api/open/pr/web/7", "", sameOrigin).AssertNoContent()
	tests.Do(client, "POST", "/api/open/pr/web/8", "", sameOrigin).AssertNotFound()
	tests.Do(client, "POST", "/api/open/pr/web/x", "", sameOrigin).AssertBadRequest()
	if got := mac.Opened(); !slices.Equal(got, []string{"https://bitbucket.org/acme/web/pull-requests/7"}) {
		t.Fatalf("opened = %q", got)
	}
}

func TestPullRequestErrors(t *testing.T) {
	cases := []struct {
		name     string
		settings string
		answer   httpclienttest.Answer
		want     string
	}{
		{"no settings file", "", httpclienttest.Status(200), bitbucket.ErrorNotConfigured},
		{"broken settings", `{"email":`, httpclienttest.Status(200), bitbucket.ErrorInvalidSettings},
		{"repo with a path", `{"email":"a@b.c","token":"t","workspace":"acme","repos":["../x"]}`, httpclienttest.Status(200), bitbucket.ErrorInvalidSettings},
		{"rejected token", bitbucketSettings, httpclienttest.Status(401), bitbucket.ErrorRejected},
		{"offline", bitbucketSettings, httpclienttest.FailedConnection(), bitbucket.ErrorUnavailable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			client := tests.New(t)
			if c.settings != "" {
				writeDeskFile(t, client, "bitbucket.json", c.settings)
			}
			httpclienttest.New(client).Respond("*", c.answer)
			if snap := pullRequests(t, client); snap.Error != c.want || snap.PullRequests == nil {
				t.Fatalf("snapshot = %+v, want error %q", snap, c.want)
			}
		})
	}
}

func TestPullRequestsSurviveAnOutage(t *testing.T) {
	client := tests.New(t)
	writeDeskFile(t, client, "bitbucket.json", `{"email":"dev@example.com","token":"t","workspace":"acme"}`)
	httpclienttest.New(client).
		Respond("api.bitbucket.org/2.0/user", httpclienttest.NewSequence(
			httpclienttest.JSON(map[string]string{"uuid": "{me}"}), httpclienttest.FailedConnection())).
		Respond("*/workspaces/acme/pullrequests/*state=OPEN*", httpclienttest.Text(`{"values":[`+prJSON("api", "1", "Kept", "aaa111", "")+`]}`)).
		Respond("*", httpclienttest.Text(`{"values":[]}`))

	first := pullRequests(t, client)
	second := pullRequests(t, client)
	if len(first.PullRequests) != 1 || len(second.PullRequests) != 1 || second.Error != bitbucket.ErrorUnavailable || !second.UpdatedAt.Equal(*first.UpdatedAt) {
		t.Fatalf("first = %+v, second = %+v", first, second)
	}
}
