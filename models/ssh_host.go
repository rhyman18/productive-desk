package models

import "time"

// SSHHost is a saved SSH shortcut; ID is 12 random hex characters and Position keeps the list order.
type SSHHost struct {
	ID        string    `json:"id"`
	User      string    `json:"user"`
	Host      string    `json:"host"`
	Port      int       `json:"port"`
	Position  int       `json:"position"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (SSHHost) TableName() string { return "ssh_hosts" }
