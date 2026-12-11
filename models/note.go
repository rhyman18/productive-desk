package models

import "time"

// Note is the single scratchpad row; Version goes up by one on every save.
type Note struct {
	ID        int64     `json:"id"`
	Text      string    `json:"text"`
	Version   int64     `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
