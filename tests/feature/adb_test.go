package feature_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	deskconfig "app/internal/config"
	"app/tests"
)

// NOTE: these cases all fail before adb or scrcpy would run; deskd must never start the adb server,
// so /api/adb/start and a connect to a valid address are not exercised here.
func TestADBActionsValidateBeforeRunningAnything(t *testing.T) {
	dir := t.TempDir()
	client := tests.NewDesk(t, func(c *deskconfig.Config) {
		c.AdbPath, c.ScrcpyPath, c.ApkInstallScript = filepath.Join(dir, "adb"), filepath.Join(dir, "scrcpy"), ""
	})
	mac := tests.FakeMac(client)

	tests.Do(client, "POST", "/api/adb/--help/mirror", "", sameOrigin).AssertNotFound().AssertExactJSON(map[string]string{"error": "device tidak ditemukan"})
	tests.Do(client, "POST", "/api/adb/x/logcat", "", sameOrigin).AssertNotFound()
	tests.Do(client, "POST", "/api/adb/x/reconnect", "", sameOrigin).AssertNotFound()
	tests.Do(client, "POST", "/api/adb/x/reboot", "", sameOrigin).AssertNotFound().AssertExactJSON(map[string]string{"error": "unknown action"})
	tests.Do(client, "POST", "/api/adb/connect", `{"ip":"not-an-ip","port":5555}`, sameOrigin).AssertBadRequest().AssertExactJSON(map[string]string{"error": "IP atau port tidak valid"})
	tests.Do(client, "POST", "/api/adb/connect", `{"ip":"10.0.0.5","port":70000}`, sameOrigin).AssertBadRequest()
	tests.Do(client, "POST", "/api/adb/connect", `{"ip":"10.0.0.5","port":5555,"x":1}`, sameOrigin).AssertBadRequest().AssertExactJSON(map[string]string{"error": "invalid JSON body"})
	tests.Do(client, "POST", "/api/adb/install", `{"ip":"10.0.0.5","port":5555}`, sameOrigin).AssertNotFound().AssertSee("apkInstallScript")
	tests.Do(client, "POST", "/api/adb/start", "", map[string]string{"Sec-Fetch-Site": "cross-site"}).AssertForbidden()

	if got := mac.All(); len(got) != 0 {
		t.Fatalf("ran %q", got)
	}
}

// NOTE: proves ADB runs its commands through the fake. The install script is empty on purpose: if the
// fake did not reach ADB, this would open a real Terminal window that runs nothing.
func TestADBActionsRunThroughTheFakeMac(t *testing.T) {
	script := filepath.Join(t.TempDir(), "install.sh")
	if err := os.WriteFile(script, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", t.TempDir())
	client := tests.NewDesk(t, func(c *deskconfig.Config) { c.ApkInstallScript = script })
	mac := tests.FakeMac(client)

	tests.Do(client, "POST", "/api/adb/install", `{"ip":"not-an-ip","port":5555}`, sameOrigin).AssertBadRequest().AssertExactJSON(map[string]string{"error": "IP atau port tidak valid"})
	tests.Do(client, "POST", "/api/adb/install", `{"ip":"10.0.0.5","port":70000}`, sameOrigin).AssertBadRequest()
	if got := mac.All(); len(got) != 0 {
		t.Fatalf("ran %q", got)
	}
	tests.Do(client, "POST", "/api/adb/install", `{"ip":"","port":5555}`, sameOrigin).AssertNoContent()
	if got := mac.Calls("open"); len(got) != 1 || !strings.HasPrefix(got[0], "-a Terminal ") {
		t.Fatalf("open calls = %q", got)
	}
}
