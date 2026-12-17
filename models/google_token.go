package models

import "time"

// GoogleToken is the single saved Google Calendar OAuth token (id 1).
type GoogleToken struct {
	ID           int64      `json:"id"`
	AccessToken  string     `json:"-"`
	RefreshToken string     `json:"-"`
	TokenType    string     `json:"token_type"`
	Scope        string     `json:"scope"`
	Expiry       *time.Time `json:"expiry"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}
