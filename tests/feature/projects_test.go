package feature_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	deskconfig "app/internal/config"
	"app/internal/projects"
	"app/tests"
)

func TestRecentProjects(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "api-go"), 0o755)
	os.WriteFile(filepath.Join(root, "api-go", "go.mod"), []byte("module x"), 0o644)
	client := tests.NewDesk(t, func(c *deskconfig.Config) { c.ProjectsRoot = root })
	mac := tests.FakeMac(client)

	res := tests.Do(client, "GET", "/api/state", "", nil).AssertOK()
	var st struct {
		Projects []projects.Project `json:"projects"`
	}
	if err := json.Unmarshal([]byte(res.Body), &st); err != nil || len(st.Projects) != 1 || st.Projects[0].Kind != "go" {
		t.Fatalf("state = %s", res.Body)
	}

	tests.Do(client, "POST", "/api/open/project/api-go", "", sameOrigin).AssertNoContent()
	tests.Do(client, "POST", "/api/open/project/missing", "", sameOrigin).AssertNotFound()
	tests.Do(client, "POST", "/api/open/project/..%2F..%2Fetc", "", sameOrigin).AssertBadRequest()
	tests.Do(client, "POST", "/api/open/project/.git", "", sameOrigin).AssertBadRequest()

	if got := mac.Opened(); len(got) != 1 || !strings.HasSuffix(got[0], filepath.Join(root, "api-go")) {
		t.Fatalf("opened = %q", got)
	}
}
