package feature_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"app/internal/apps"
	"app/tests"
)

var sameOrigin = map[string]string{"Origin": "http://127.0.0.1:7777", "Sec-Fetch-Site": "same-origin"}

func TestAppAndFolderLaunchers(t *testing.T) {
	client := tests.New(t)
	mac := tests.FakeMac(client)

	res := tests.Do(client, "GET", "/api/state", "", nil).AssertOK()
	var st struct {
		Apps    []apps.App    `json:"apps"`
		Folders []apps.Folder `json:"folders"`
	}
	if err := json.Unmarshal([]byte(res.Body), &st); err != nil || len(st.Apps) == 0 || len(st.Folders) == 0 {
		t.Fatalf("state = %s", res.Body)
	}
	if i := slices.IndexFunc(st.Apps, func(a apps.App) bool { return a.ID == "vscode" }); i < 0 || !st.Apps[i].Running {
		t.Fatalf("vscode should be detected as running: %+v", st.Apps)
	}

	tests.Do(client, "POST", "/api/open/app/vscode", "", sameOrigin).AssertNoContent()
	tests.Do(client, "POST", "/api/open/folder/codebase", "", sameOrigin).AssertNoContent()
	tests.Do(client, "POST", "/api/open/app/unknown", "", sameOrigin).AssertNotFound().AssertExactJSON(map[string]string{"error": "not found"})
	tests.Do(client, "POST", "/api/open/app/Bad_ID", "", sameOrigin).AssertBadRequest().AssertExactJSON(map[string]string{"error": "invalid app id"})
	tests.Do(client, "POST", "/api/open/folder/Bad_ID", "", sameOrigin).AssertBadRequest()

	want := []string{"-a /Applications/Visual Studio Code.app"}
	if got := mac.Opened(); len(got) != 2 || got[0] != want[0] {
		t.Fatalf("opened = %q", got)
	}
}

func TestCrossSiteRequestsAreRejected(t *testing.T) {
	client := tests.New(t)
	mac := tests.FakeMac(client)
	cases := []struct {
		name    string
		headers map[string]string
		want    int
	}{
		{"foreign origin", map[string]string{"Origin": "https://evil.example"}, http.StatusForbidden},
		{"cross-site fetch", map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
		{"same-site fetch", map[string]string{"Sec-Fetch-Site": "same-site"}, http.StatusForbidden},
		{"localhost origin", map[string]string{"Origin": "http://localhost:7777"}, http.StatusNoContent},
		{"no origin (curl)", nil, http.StatusNoContent},
	}
	for _, c := range cases {
		if res := tests.Do(client, "POST", "/api/open/app/vscode", "", c.headers); res.Status != c.want {
			t.Errorf("%s: status %d, want %d", c.name, res.Status, c.want)
		}
	}
	if got := mac.Opened(); len(got) != 2 {
		t.Fatalf("only the two allowed requests may open anything: %q", got)
	}
}
