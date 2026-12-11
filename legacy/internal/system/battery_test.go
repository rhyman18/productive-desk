package system

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type staticRunner []byte

func (r staticRunner) Run(context.Context, string, ...string) ([]byte, error) { return r, nil }

func writeReport(t *testing.T, updated time.Time) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bt-battery.json")
	body := `{"updatedAt":"` + updated.UTC().Format(time.RFC3339) + `","devices":[` +
		`{"name":"ATLAS-BT","battery":70},{"name":"essential75-2","battery":44},` +
		`{"name":"Magic Trackpad","battery":10},{"name":"Old Mouse","battery":50},{"name":"Bogus","battery":140}]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func refreshWith(t *testing.T, batteryPath string) map[string]Device {
	t.Helper()
	b := NewBluetooth(staticRunner(profilerJSON), batteryPath, slog.New(slog.NewTextHandler(io.Discard, nil)))
	b.refresh(context.Background())
	byName := map[string]Device{}
	for _, d := range b.Snapshot().Devices {
		byName[d.Name] = d
	}
	return byName
}

func level(d Device) int {
	if d.Battery == nil {
		return -1
	}
	return *d.Battery
}

func TestRefreshMergesFreshBatteryReport(t *testing.T) {
	got := refreshWith(t, writeReport(t, time.Now().Add(-2*time.Minute)))
	for name, want := range map[string]int{"ATLAS-BT": 70, "Essential75-2": 44, "Magic Trackpad": 85, "Old Mouse": -1} {
		if l := level(got[name]); l != want {
			t.Errorf("%s battery = %d, want %d", name, l, want)
		}
	}
}

func TestRefreshIgnoresStaleOrMissingReport(t *testing.T) {
	for name, path := range map[string]string{
		"stale":   writeReport(t, time.Now().Add(-time.Hour)),
		"missing": filepath.Join(t.TempDir(), "none.json"),
	} {
		got := refreshWith(t, path)
		if l := level(got["ATLAS-BT"]); l != -1 {
			t.Errorf("%s: ATLAS-BT battery = %d, want none", name, l)
		}
		if len(got) != 4 {
			t.Errorf("%s: devices should still be listed, got %d", name, len(got))
		}
	}
}

func TestReadBatteryReportRejectsGarbage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bt-battery.json")
	os.WriteFile(path, []byte("nope"), 0o600)
	if _, err := ReadBatteryReport(path); err == nil {
		t.Fatal("expected parse error")
	}
	got := refreshWith(t, path)
	if len(got) != 4 || level(got["ATLAS-BT"]) != -1 {
		t.Fatalf("garbage report should be ignored: %+v", got)
	}
}
