package feature_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"app/internal/claude"
	"app/services"
	"app/tests"
)

func claudeStatus(t *testing.T, client *laraveltest.Client) (claude.Status, []string) {
	t.Helper()
	var st struct {
		Claude   claude.Status `json:"claude"`
		Warnings []string      `json:"warnings"`
	}
	res := tests.Do(client, "GET", "/api/state", "", nil).AssertOK()
	if err := json.Unmarshal([]byte(res.Body), &st); err != nil {
		t.Fatal(err)
	}
	return st.Claude, st.Warnings
}

func ago(d time.Duration) string { return time.Now().Add(-d).UTC().Format(time.RFC3339) }

func TestClaudeLimits(t *testing.T) {
	client := tests.New(t)
	writeDeskFile(t, client, "claude-usage.json", fmt.Sprintf(`{"five":{"percentUsed":38.6,"resetsAt":%q},"week":{"percentUsed":61,"resetsAt":%q}}`,
		ago(time.Minute), ago(-time.Hour)))

	st, warnings := claudeStatus(t, client)
	if len(warnings) != 0 || st.Stale || st.LimitsAt == nil {
		t.Fatalf("status = %+v, warnings = %q", st, warnings)
	}
	if len(st.Limits) != 2 || st.Limits[0].Used != 38 || !st.Limits[0].Expired || st.Limits[1].Used != 61 || st.Limits[1].Expired {
		t.Fatalf("limits = %+v", st.Limits)
	}
}

func TestClaudeWithoutData(t *testing.T) {
	client := tests.New(t)
	if st, warnings := claudeStatus(t, client); len(warnings) != 0 || st.LimitsAt != nil || st.Limits == nil || st.Stale {
		t.Fatalf("a missing file is not an error: %+v, warnings = %q", st, warnings)
	}

	writeDeskFile(t, client, "claude-usage.json", `{"five":`)
	if st, warnings := claudeStatus(t, client); !slices.Equal(warnings, []string{"claude"}) || st.Limits == nil || len(st.Limits) != 0 {
		t.Fatalf("a broken file is a warning: %+v, warnings = %q", st, warnings)
	}
}

func TestClaudeDataTurnsStale(t *testing.T) {
	client := tests.New(t)
	writeDeskFile(t, client, "claude-usage.json", fmt.Sprintf(`{"week":{"percentUsed":5,"resetsAt":%q}}`, ago(-time.Hour)))
	path := filepath.Join(services.From(client.Context()).Dir, "claude-usage.json")
	old := time.Now().Add(-4 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if st, _ := claudeStatus(t, client); !st.Stale || len(st.Limits) != 1 {
		t.Fatalf("status = %+v", st)
	}
}
