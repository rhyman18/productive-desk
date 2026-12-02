package system

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"testing"

	"desk/internal/config"
)

func TestParseListening(t *testing.T) {
	out := `p775
f8
n127.0.0.1:2019
p855
f12
n*:3306
p901
f4
n[::1]:6379
f5
n127.0.0.1:5432
p902
fcwd
nnot-a-port
`
	got := ParseListening([]byte(out))
	for _, p := range []int{2019, 3306, 5432, 6379} {
		if !got[p] {
			t.Fatalf("port %d should be listening: %v", p, got)
		}
	}
	if len(got) != 4 {
		t.Fatalf("unexpected ports: %v", got)
	}
}

func TestParseContainers(t *testing.T) {
	data := `[
 {"Names":["/web"],"State":"running","Ports":[{"IP":"0.0.0.0","PrivatePort":8080,"PublicPort":9007},{"IP":"::","PrivatePort":8080,"PublicPort":9007},{"IP":"0.0.0.0","PrivatePort":3000,"PublicPort":9001},{"PrivatePort":9000}]},
 {"Names":["/app"],"State":"running","Ports":[{"PrivatePort":9000,"Type":"tcp"}]},
 {"Names":[],"State":"running"}
]`
	got, err := ParseContainers([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"name":"app","ports":[],"up":true,"docker":true},{"name":"web","ports":[9001,9007],"up":true,"docker":true}]`
	if b, _ := json.Marshal(got); string(b) != want {
		t.Fatalf("got %s", b)
	}
}

func TestRefreshMergesContainers(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/containers/json" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `[{"Names":["/db"],"State":"running","Ports":[{"PublicPort":33060}]}]`)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	services := []config.Service{{Name: "MySQL", Port: 33060}, {Name: "Redis", Port: 6379}}
	p := NewPorts(staticRunner("n*:6379\n"), services, sock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	p.refresh(context.Background())
	want := `[{"name":"Redis","ports":[6379],"up":true},{"name":"db","ports":[33060],"up":true,"docker":true}]`
	if b, _ := json.Marshal(p.Snapshot()); string(b) != want {
		t.Fatalf("got %s", b)
	}

	srv.Close()
	p.refresh(context.Background())
	want = `[{"name":"MySQL","ports":[33060],"up":false},{"name":"Redis","ports":[6379],"up":true}]`
	if b, _ := json.Marshal(p.Snapshot()); string(b) != want {
		t.Fatalf("docker down: got %s", b)
	}
}
