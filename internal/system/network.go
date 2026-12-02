package system

import (
	"bufio"
	"context"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"desk/internal/execx"
)

const (
	KindEthernet = "ethernet"
	KindWiFi     = "wifi"
	KindOther    = "other"
	KindNone     = "none"
)

type NetworkStatus struct {
	Kind   string `json:"kind"`
	Port   string `json:"port,omitempty"`
	Device string `json:"device,omitempty"`
	IP     string `json:"ip,omitempty"`
	Online bool   `json:"online"`
}

type HardwarePort struct {
	Name   string
	Device string
}

type Interface struct {
	Active bool
	IPv4   string
}

var probeAddrs = []string{"1.1.1.1:443", "8.8.8.8:443"}

type Network struct {
	run  execx.Runner
	log  *slog.Logger
	dial func(ctx context.Context, addr string) error

	mu   sync.RWMutex
	snap NetworkStatus
	set  bool
}

func NewNetwork(run execx.Runner, log *slog.Logger) *Network {
	d := &net.Dialer{Timeout: 3 * time.Second}
	return &Network{
		run: run,
		log: log,
		dial: func(ctx context.Context, addr string) error {
			c, err := d.DialContext(ctx, "tcp", addr)
			if err == nil {
				c.Close()
			}
			return err
		},
		snap: NetworkStatus{Kind: KindNone},
	}
}

func (n *Network) Snapshot() NetworkStatus {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.snap
}

func (n *Network) Run(ctx context.Context, every time.Duration) {
	poll(ctx, every, n.refresh)
}

func (n *Network) refresh(ctx context.Context) {
	st := n.Detect(ctx)
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.set || st.Kind != n.snap.Kind || st.Online != n.snap.Online {
		n.log.Info("network status", "kind", st.Kind, "device", st.Device, "online", st.Online)
	}
	n.snap, n.set = st, true
}

func (n *Network) Detect(ctx context.Context) NetworkStatus {
	out, err := n.run.Run(ctx, "networksetup", "-listallhardwareports")
	if err != nil {
		n.log.Warn("list hardware ports failed", "err", err)
	}
	ports := ParseHardwarePorts(out)

	out, err = n.run.Run(ctx, "ifconfig")
	if err != nil {
		n.log.Warn("ifconfig failed", "err", err)
	}
	ifaces := ParseIfconfig(out)

	out, _ = n.run.Run(ctx, "route", "-n", "get", "default")
	st := Choose(ports, ifaces, ParseDefaultRoute(out))
	if st.Kind != KindNone {
		st.Online = n.online(ctx)
	}
	return st
}

func (n *Network) online(ctx context.Context) bool {
	for _, addr := range probeAddrs {
		if n.dial(ctx, addr) == nil {
			return true
		}
	}
	return false
}

func ParseHardwarePorts(data []byte) []HardwarePort {
	var ports []HardwarePort
	var cur HardwarePort
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if v, ok := strings.CutPrefix(line, "Hardware Port:"); ok {
			cur = HardwarePort{Name: strings.TrimSpace(v)}
			continue
		}
		if v, ok := strings.CutPrefix(line, "Device:"); ok && cur.Name != "" {
			cur.Device = strings.TrimSpace(v)
			ports = append(ports, cur)
			cur = HardwarePort{}
		}
	}
	return ports
}

func ParseIfconfig(data []byte) map[string]Interface {
	res := map[string]Interface{}
	name := ""
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		raw := sc.Text()
		if raw == "" {
			continue
		}
		if raw[0] != ' ' && raw[0] != '\t' {
			if i := strings.Index(raw, ":"); i > 0 {
				name = raw[:i]
				res[name] = Interface{}
			}
			continue
		}
		if name == "" {
			continue
		}
		it := res[name]
		fields := strings.Fields(raw)
		switch {
		case len(fields) >= 2 && fields[0] == "inet" && it.IPv4 == "":
			it.IPv4 = fields[1]
		case len(fields) >= 2 && fields[0] == "status:":
			it.Active = fields[1] == "active"
		}
		res[name] = it
	}
	return res
}

func ParseDefaultRoute(data []byte) string {
	for _, line := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "interface:"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func portKind(name string) string {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "wi-fi") || strings.Contains(n, "airport"):
		return KindWiFi
	case strings.Contains(n, "ethernet") || strings.HasSuffix(n, " lan") || strings.Contains(n, " lan "):
		return KindEthernet
	default:
		return KindOther
	}
}

// NOTE: when a VPN (NetBird/utun) owns the default route, fall back to the active physical port,
// preferring Ethernet over Wi-Fi, so the indicator always shows how the Mac is physically connected.
func Choose(ports []HardwarePort, ifaces map[string]Interface, defaultIface string) NetworkStatus {
	status := func(p HardwarePort) NetworkStatus {
		return NetworkStatus{Kind: portKind(p.Name), Port: p.Name, Device: p.Device, IP: ifaces[p.Device].IPv4}
	}
	for _, p := range ports {
		if p.Device == defaultIface && ifaces[p.Device].Active {
			return status(p)
		}
	}
	for _, kind := range []string{KindEthernet, KindWiFi, KindOther} {
		for _, p := range ports {
			it := ifaces[p.Device]
			if portKind(p.Name) == kind && it.Active && it.IPv4 != "" && !strings.HasPrefix(it.IPv4, "169.254.") {
				return status(p)
			}
		}
	}
	return NetworkStatus{Kind: KindNone}
}
