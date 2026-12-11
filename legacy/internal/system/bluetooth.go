package system

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"desk/internal/execx"
)

type Device struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Connected bool   `json:"connected"`
	Battery   *int   `json:"battery,omitempty"`
}

type BluetoothSnapshot struct {
	Devices   []Device   `json:"devices"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
	Error     string     `json:"error,omitempty"`
}

type Bluetooth struct {
	run         execx.Runner
	batteryPath string
	log         *slog.Logger
	batteryErr  string

	mu   sync.RWMutex
	snap BluetoothSnapshot
}

func NewBluetooth(run execx.Runner, batteryPath string, log *slog.Logger) *Bluetooth {
	return &Bluetooth{run: run, batteryPath: batteryPath, log: log, snap: BluetoothSnapshot{Devices: []Device{}}}
}

func (b *Bluetooth) Snapshot() BluetoothSnapshot {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.snap
}

func (b *Bluetooth) Run(ctx context.Context, every time.Duration) {
	poll(ctx, every, b.refresh)
}

func (b *Bluetooth) refresh(ctx context.Context) {
	out, err := b.run.Run(ctx, "system_profiler", "SPBluetoothDataType", "-json")
	var devices []Device
	if err == nil {
		devices, err = ParseBluetooth(out)
	}
	if err == nil && b.batteryPath != "" {
		b.mergeBattery(devices, time.Now())
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	if err != nil {
		if b.snap.Error == "" {
			b.log.Warn("bluetooth refresh failed", "err", err)
		}
		b.snap.Error = "unavailable"
		return
	}
	now := time.Now()
	b.snap = BluetoothSnapshot{Devices: devices, UpdatedAt: &now}
}

func (b *Bluetooth) mergeBattery(devices []Device, now time.Time) {
	r, err := ReadBatteryReport(b.batteryPath)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) && err.Error() != b.batteryErr {
			b.log.Warn("bluetooth battery report unreadable", "path", b.batteryPath, "err", err)
		}
		b.batteryErr = err.Error()
		return
	}
	b.batteryErr = ""
	if r.Fresh(now) {
		applyBattery(devices, r)
	}
}

var inputKinds = map[string]bool{"keyboard": true, "mouse": true, "trackpad": true}

func ParseBluetooth(data []byte) ([]Device, error) {
	var root struct {
		Items []map[string]json.RawMessage `json:"SPBluetoothDataType"`
	}
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("parse system_profiler output: %w", err)
	}

	devices := []Device{}
	for _, item := range root.Items {
		for key, connected := range map[string]bool{"device_connected": true, "device_not_connected": false} {
			raw, ok := item[key]
			if !ok {
				continue
			}
			var list []map[string]map[string]any
			if err := json.Unmarshal(raw, &list); err != nil {
				return nil, fmt.Errorf("parse %s: %w", key, err)
			}
			for _, entry := range list {
				for name, props := range entry {
					kind := strings.ToLower(strings.TrimSpace(fmt.Sprint(props["device_minorType"])))
					if !connected && !inputKinds[kind] {
						continue
					}
					devices = append(devices, Device{Name: name, Kind: kind, Connected: connected, Battery: battery(props)})
				}
			}
		}
	}
	sort.SliceStable(devices, func(i, j int) bool {
		if devices[i].Connected != devices[j].Connected {
			return devices[i].Connected
		}
		return devices[i].Name < devices[j].Name
	})
	return devices, nil
}

func battery(props map[string]any) *int {
	keys := []string{"device_batteryLevelMain", "device_batteryLevel"}
	for k := range props {
		if strings.HasPrefix(k, "device_batteryLevel") && k != keys[0] && k != keys[1] {
			keys = append(keys, k)
		}
	}
	for _, k := range keys {
		v, ok := props[k].(string)
		if !ok {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(v, "%")))
		if err == nil && n >= 0 && n <= 100 {
			return &n
		}
	}
	return nil
}

func poll(ctx context.Context, every time.Duration, fn func(context.Context)) {
	fn(ctx)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			fn(ctx)
		}
	}
}
