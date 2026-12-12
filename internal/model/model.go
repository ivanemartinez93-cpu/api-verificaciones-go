package model

import "time"

type Verification struct {
	ID        string    `json:"id"`
	Source    string    `json:"source"`
	Status    string    `json:"status"`
	SHA256    string    `json:"sha256"`
	CreatedAt time.Time `json:"created_at"`
}
