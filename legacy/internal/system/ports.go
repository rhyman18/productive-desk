package system

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"desk/internal/config"
	"desk/internal/execx"
)

type ServiceStatus struct {
	Name   string `json:"name"`
	Ports  []int  `json:"ports"`
	Up     bool   `json:"up"`
	Docker bool   `json:"docker,omitempty"`
}

// NOTE: services are detected from listening sockets instead of dialing them, so Postgres and MySQL
// don't log a broken connection every poll. Containers are read from the Docker Engine API socket
// instead of spawning `docker ps`; a stopped engine just refuses the connection.
type Ports struct {
	run          execx.Runner
	services     []config.Service
	docker       *http.Client
	log          *slog.Logger
	failed       bool
	dockerFailed bool

	mu   sync.RWMutex
	snap []ServiceStatus
}

func NewPorts(run execx.Runner, services []config.Service, dockerSocket string, log *slog.Logger) *Ports {
	snap := make([]ServiceStatus, len(services))
	for i, s := range services {
		snap[i] = ServiceStatus{Name: s.Name, Ports: []int{s.Port}}
	}
	docker := &http.Client{
		Timeout: 3 * time.Second,
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", dockerSocket)
			},
		},
	}
	return &Ports{run: run, services: services, docker: docker, log: log, snap: snap}
}

func (p *Ports) Snapshot() []ServiceStatus {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.snap
}

func (p *Ports) Run(ctx context.Context, every time.Duration) {
	poll(ctx, every, p.refresh)
}

func (p *Ports) refresh(ctx context.Context) {
	containers, err := p.containers(ctx)
	if (err != nil) != p.dockerFailed {
		p.log.Info("docker engine", "reachable", err == nil, "err", err)
	}
	p.dockerFailed = err != nil
	published := map[int]bool{}
	for _, c := range containers {
		for _, port := range c.Ports {
			published[port] = true
		}
	}

	snap := []ServiceStatus{}
	if len(p.services) > 0 {
		// NOTE: netstat started from a launchd agent shows no TCP sockets on this macOS, so lsof is used.
		// It only sees listeners owned by this user (Homebrew services, OrbStack/Docker port forwards).
		out, err := p.run.Run(ctx, "lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-Fn")
		if err != nil && !p.failed {
			p.log.Warn("lsof failed", "err", err)
		}
		p.failed = err != nil
		listening := ParseListening(out)
		for _, s := range p.services {
			if !published[s.Port] {
				snap = append(snap, ServiceStatus{Name: s.Name, Ports: []int{s.Port}, Up: err == nil && listening[s.Port]})
			}
		}
	}
	snap = append(snap, containers...)

	p.mu.Lock()
	prev := p.snap
	p.snap = snap
	p.mu.Unlock()
	if now := upNames(snap); now != upNames(prev) {
		p.log.Info("services up", "names", now)
	}
}

func (p *Ports) containers(ctx context.Context) ([]ServiceStatus, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/containers/json", nil)
	if err != nil {
		return nil, err
	}
	res, err := p.docker.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("docker api: %s", res.Status)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("read containers: %w", err)
	}
	return ParseContainers(body)
}

func ParseContainers(data []byte) ([]ServiceStatus, error) {
	var list []struct {
		Names []string
		State string
		Ports []struct{ PublicPort int }
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("decode containers: %w", err)
	}
	out := make([]ServiceStatus, 0, len(list))
	for _, c := range list {
		if len(c.Names) == 0 {
			continue
		}
		s := ServiceStatus{Name: strings.TrimPrefix(c.Names[0], "/"), Ports: []int{}, Up: c.State == "running", Docker: true}
		for _, port := range c.Ports {
			if port.PublicPort > 0 && !slices.Contains(s.Ports, port.PublicPort) {
				s.Ports = append(s.Ports, port.PublicPort)
			}
		}
		slices.Sort(s.Ports)
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b ServiceStatus) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func upNames(list []ServiceStatus) string {
	var names []string
	for _, s := range list {
		if s.Up {
			names = append(names, s.Name)
		}
	}
	return strings.Join(names, ", ")
}

func ParseListening(out []byte) map[int]bool {
	ports := map[int]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		name, ok := strings.CutPrefix(line, "n")
		i := strings.LastIndex(name, ":")
		if !ok || i < 0 {
			continue
		}
		if n, err := strconv.Atoi(name[i+1:]); err == nil {
			ports[n] = true
		}
	}
	return ports
}
