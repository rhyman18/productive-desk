package feature_test

import (
	"encoding/json"
	"testing"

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
