package feature_test

import (
	"context"
	"errors"
	"net"
	"strconv"
	"testing"

	"go.laravel.com/laraveltest"

	"app/services"
	"app/tests"
)

type shortcutsDown struct{}

func (shortcutsDown) Run(_ context.Context, name string, _ ...string) ([]byte, error) {
	if name == "shortcuts" {
		return nil, errors.New("shortcuts: command not found")
	}
	return nil, nil
}

func closedPort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return strconv.Itoa(port)
}

func TestDoctorReportsShortcutsListFailureOnce(t *testing.T) {
	port := closedPort(t)
	client := tests.New(t, laraveltest.Env(map[string]string{"SERVER_PORT": port}))
	services.From(client.Context()).Mac.Run = shortcutsDown{}

	res := client.Command("doctor")
	res.AssertSuccessful()
	res.AssertOutputContains("MISSING  shortcuts")
	res.AssertOutputMissing("create it in the Shortcuts app")
	res.AssertOutputContains("ok       database               migrated")
	res.AssertOutputContains("MISSING  google token           run `make auth`")
	res.AssertOutputContains("MISSING  bitbucket")
	res.AssertOutputContains("MISSING  claude data            not complete yet")
	res.AssertOutputContains("not running on http://127.0.0.1:" + port + "/up")
}
