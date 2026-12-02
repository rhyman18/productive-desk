package system

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

const batteryMaxAge = 15 * time.Minute

type BatteryReport struct {
	UpdatedAt time.Time      `json:"updatedAt"`
	Devices   []BatteryLevel `json:"devices"`
}

type BatteryLevel struct {
	Name    string `json:"name"`
	Battery int    `json:"battery"`
}

func ReadBatteryReport(path string) (BatteryReport, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return BatteryReport{}, err
	}
	var r BatteryReport
	if err := json.Unmarshal(data, &r); err != nil {
		return BatteryReport{}, fmt.Errorf("parse %s: %w", path, err)
	}
	return r, nil
}

func (r BatteryReport) Fresh(now time.Time) bool {
	return !r.UpdatedAt.IsZero() && now.Sub(r.UpdatedAt) <= batteryMaxAge
}

func applyBattery(devices []Device, r BatteryReport) {
	for i := range devices {
		d := &devices[i]
		if !d.Connected || d.Battery != nil {
			continue
		}
		for _, l := range r.Devices {
			if l.Battery < 0 || l.Battery > 100 || !strings.EqualFold(strings.TrimSpace(l.Name), d.Name) {
				continue
			}
			level := l.Battery
			d.Battery = &level
			break
		}
	}
}
