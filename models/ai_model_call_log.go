package models

import "time"

// AIModelCallLog records every call to a model. The daily allowance for the system's
// shared models and the monthly tokens of the Website Builder are counted from it.
type AIModelCallLog struct {
	ID         uint   `json:"id" gorm:"primaryKey"`
	UserID     uint   `json:"user_id" gorm:"not null;index:idx_call_log_user_day"`
	AIModelID  uint   `json:"ai_model_id" gorm:"not null;index"`
	IsSystem   bool   `json:"is_system" gorm:"not null;default:false;index:idx_call_log_user_day"`
	Attempt    int    `json:"attempt" gorm:"not null"`
	Status     string `json:"status" gorm:"type:varchar(20);not null"`
	ErrorClass string `json:"error_class,omitempty" gorm:"type:varchar(20)"`
	// HTTPStatus is the provider's status on a failure (503 busy, 429 limited…), 0 when unknown.
	HTTPStatus int   `json:"http_status,omitempty"`
	LatencyMS  int64 `json:"latency_ms"`
	// Tokens is what the provider reported for a successful call (prompt and answer), 0 when
	// it reported nothing. The Website Builder's monthly limit adds these up.
	Tokens    int       `json:"tokens"`
	CreatedAt time.Time `json:"created_at" gorm:"index:idx_call_log_user_day"`
}
