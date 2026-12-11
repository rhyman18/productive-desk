package feature_test

import (
	"encoding/json"
	"path/filepath"
	"testing"

	deskconfig "app/internal/config"
	"app/tests"
)

func TestState(t *testing.T) {
	client := tests.New(t)

	res := tests.Do(client, "GET", "/api/state", "", nil).
		AssertOK().
		AssertHeader("Cache-Control", "no-store").
		AssertHeader("Content-Type", "application/json")

	var body map[string]json.RawMessage
	if err := json.Unmarshal([]byte(res.Body), &body); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"now", "bluetooth", "network", "adb", "services"} {
		if _, ok := body[key]; !ok {
			t.Errorf("state is missing %q: %s", key, res.Body)
		}
	}
	tests.Do(client, "GET", "/api/state", "", map[string]string{"X-Desk-Token": ""}).AssertUnauthorized()
}

func TestSystemPollersRunThroughTheFakeMac(t *testing.T) {
	client := tests.NewDesk(t, func(c *deskconfig.Config) {
		c.DockerSocket = filepath.Join(t.TempDir(), "docker.sock")
	})
	mac := tests.FakeMac(client)

	for _, tick := range []string{"bluetooth", "network", "ports"} {
		if err := client.Tick(tick); err != nil {
			t.Fatal(err)
		}
	}
	for _, cmd := range []string{"system_profiler", "networksetup", "lsof"} {
		if len(mac.Calls(cmd)) == 0 {
			t.Errorf("%s did not reach the fake, which saw %q", cmd, mac.All())
		}
	}
}
