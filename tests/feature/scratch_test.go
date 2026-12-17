package feature_test

import (
	"encoding/json"
	"strings"
	"testing"

	"go.laravel.com/webtest"

	"app/internal/scratch"
	"app/tests"
)

func TestScratchpad(t *testing.T) {
	client := tests.New(t)
	put := func(text, version string, headers map[string]string) *webtest.Response {
		body, _ := json.Marshal(map[string]string{"text": text, "version": version})
		return tests.Do(client, "PUT", "/api/scratch", string(body), headers)
	}

	tests.Do(client, "GET", "/api/scratch", "", nil).AssertOK().AssertExactJSON(map[string]string{"text": "", "version": ""})

	var saved scratch.Note
	res := put("  ip 10.0.0.1\n", "", sameOrigin).AssertOK()
	if err := json.Unmarshal([]byte(res.Body), &saved); err != nil || saved.Text != "  ip 10.0.0.1\n" || saved.Version != "1" {
		t.Fatalf("first save = %s", res.Body)
	}
	put("stale", "", sameOrigin).AssertConflict().AssertExactJSON(map[string]string{"error": "catatan diubah di luar dashboard"})
	put("x", saved.Version, map[string]string{"Sec-Fetch-Site": "cross-site"}).AssertForbidden()
	put(strings.Repeat("x", scratch.MaxBytes+1), saved.Version, sameOrigin).AssertBadRequest().AssertExactJSON(map[string]string{"error": "catatan terlalu panjang (maks 8 KB)"})
	tests.Do(client, "PUT", "/api/scratch", `{"text":"x","version":"1","extra":true}`, sameOrigin).AssertBadRequest()

	put("second", saved.Version, sameOrigin).AssertOK().AssertJSONPath("version", "2")
	tests.Do(client, "GET", "/api/scratch", "", nil).AssertOK().AssertExactJSON(map[string]string{"text": "second", "version": "2"})
	tests.Do(client, "GET", "/api/scratch", "", map[string]string{"X-Desk-Token": ""}).AssertUnauthorized()
}
