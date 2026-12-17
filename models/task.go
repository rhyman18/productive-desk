package models

import "time"

// Task is one open or completed task on today's list; its index is its rank by Position.
type Task struct {
	ID        int64     `json:"id"`
	Position  int       `json:"position"`
	Text      string    `json:"text"`
	Done      bool      `json:"done"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// DoneTask is a completed task archived under the day it was last on the list.
type DoneTask struct {
	ID        int64     `json:"id"`
	Day       string    `json:"day"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TodayList is the single row holding the day the list was last rolled over and its Next line.
type TodayList struct {
	ID        int64     `json:"id"`
	Day       string    `json:"day"`
	Next      string    `json:"next"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
