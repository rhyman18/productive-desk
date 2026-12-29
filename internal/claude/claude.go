// Package claude reads claude-usage.json, the plan limits that an hourly scheduled task in the
// Claude app writes to the desk config dir.
package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

const (
	usageFile  = "claude-usage.json"
	staleAfter = 3 * time.Hour
)

type Status struct {
	Limits   []Limit    `json:"limits"`
	LimitsAt *time.Time `json:"limitsAt"`
	Stale    bool       `json:"stale"`
}

type Limit struct {
	Name     string    `json:"name"`
	Used     int       `json:"used"`
	ResetsAt time.Time `json:"resetsAt"`
	Expired  bool      `json:"expired"`
}

type window struct {
	PercentUsed float64   `json:"percentUsed"`
	ResetsAt    time.Time `json:"resetsAt"`
}

type Service struct {
	path string
	now  func() time.Time
}

func New(dir string, now func() time.Time) *Service {
	return &Service{path: filepath.Join(dir, usageFile), now: now}
}

// Read returns the plan limits. A file that isn't there yet is not an error.
func (s *Service) Read() (Status, error) {
	st := Status{Limits: []Limit{}}
	info, err := os.Stat(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, fmt.Errorf("read claude limits: %w", err)
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return st, fmt.Errorf("read claude limits: %w", err)
	}
	var file struct {
		Five *window `json:"five"`
		Week *window `json:"week"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return st, fmt.Errorf("parse %s: %w", usageFile, err)
	}

	at := info.ModTime()
	st.LimitsAt = &at
	st.Stale = s.now().Sub(at) > staleAfter
	for _, l := range []struct {
		name string
		w    *window
	}{{"5-hour limit", file.Five}, {"Weekly limit", file.Week}} {
		if l.w != nil && l.w.PercentUsed >= 0 {
			st.Limits = append(st.Limits, Limit{Name: l.name, Used: int(l.w.PercentUsed), ResetsAt: l.w.ResetsAt, Expired: !l.w.ResetsAt.After(s.now())})
		}
	}
	return st, nil
}
