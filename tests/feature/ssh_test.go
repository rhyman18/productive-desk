package feature_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"go.laravel.com/db"

	"app/internal/ssh"
	"app/tests"
)

func TestSSHShortcuts(t *testing.T) {
	client := tests.New(t)
	mac := tests.FakeMac(client)
	t.Cleanup(func() {
		for _, call := range mac.Opened() {
			os.Remove(call[strings.LastIndex(call, " ")+1:])
		}
	})

	res := tests.Do(client, "POST", "/api/ssh/connect", `{"user":"deploy","host":"10.0.0.5"}`, sameOrigin).AssertOK()
	var h ssh.Host
	if err := json.Unmarshal([]byte(res.Body), &h); err != nil || len(h.ID) != 12 || h.Port != 22 {
		t.Fatalf("connect = %s", res.Body)
	}
	tests.Do(client, "POST", "/api/ssh/connect", `{"user":"deploy","host":"10.0.0.5","port":22}`, sameOrigin).AssertOK().AssertJSONPath("id", h.ID)
	tests.Do(client, "POST", "/api/ssh/connect", `{"user":"pi","host":"raspberrypi.local","port":2222}`, sameOrigin).AssertOK()
	tests.Do(client, "POST", "/api/ssh/connect", `{"user":"-oProxyCommand=x","host":"10.0.0.5"}`, sameOrigin).
		AssertBadRequest().AssertExactJSON(map[string]string{"error": "username, IP, atau port tidak valid"})
	tests.Do(client, "POST", "/api/ssh/connect", `{"user":"deploy","host":"10.0.0.5","name":"x"}`, sameOrigin).AssertBadRequest()
	tests.Do(client, "POST", "/api/ssh/connect", `{"user":"deploy","host":"10.0.0.9"}`, map[string]string{"Origin": "http://evil.test"}).AssertForbidden()
	client.AssertDatabaseCount("ssh_hosts", 2)

	tests.Do(client, "GET", "/api/state", "", nil).AssertOK().AssertJSONCount("ssh", 2).AssertJSONPath("ssh.0.id", h.ID).AssertJSONPath("ssh.1.user", "pi")

	tests.Do(client, "POST", "/api/ssh/"+h.ID+"/open", "", sameOrigin).AssertNoContent()
	tests.Do(client, "POST", "/api/ssh/aaaaaaaaaaaa/open", "", sameOrigin).AssertNotFound().AssertExactJSON(map[string]string{"error": "shortcut SSH tidak ditemukan"})
	tests.Do(client, "POST", "/api/ssh/NOT-HEX/open", "", sameOrigin).AssertBadRequest().AssertExactJSON(map[string]string{"error": "invalid ssh id"})
	if got := mac.Opened(); len(got) != 4 {
		t.Fatalf("opened = %q", got)
	}

	tests.Do(client, "DELETE", "/api/ssh/"+h.ID, "", sameOrigin).AssertNoContent()
	tests.Do(client, "DELETE", "/api/ssh/"+h.ID, "", sameOrigin).AssertNotFound()
	tests.Do(client, "DELETE", "/api/ssh/zzz", "", sameOrigin).AssertBadRequest()
	client.AssertDatabaseCount("ssh_hosts", 1)
	client.AssertDatabaseHas("ssh_hosts", db.Values{"user": "pi", "host": "raspberrypi.local", "port": 2222, "position": 0})
}
