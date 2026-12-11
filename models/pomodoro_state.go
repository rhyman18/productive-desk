package models

import "time"

// PomodoroState is the single saved row (id 1) of the pomodoro timer.
type PomodoroState struct {
	ID          int64      `json:"id"`
	Preset      int        `json:"preset"`
	Mode        string     `json:"mode"`
	Status      string     `json:"status"`
	TotalMs     int64      `json:"total_ms"`
	RemainingMs int64      `json:"remaining_ms"`
	EndsAt      *time.Time `json:"ends_at"`
	Sessions    int        `json:"sessions"`
	Day         string     `json:"day"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}
