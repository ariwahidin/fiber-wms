package models

import "time"

// ForgotPasswordConfig stores the email sender selected for password recovery.
// ID is fixed to 1 so this remains a single application-wide setting.
type ForgotPasswordConfig struct {
	ID            uint      `json:"id" gorm:"primaryKey"`
	EmailConfigID uint      `json:"email_config_id" gorm:"not null"`
	UpdatedBy     uint      `json:"updated_by"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type PasswordResetToken struct {
	ID        uint       `json:"id" gorm:"primaryKey;autoIncrement"`
	UserID    uint       `json:"-" gorm:"not null;index"`
	TokenHash string     `json:"-" gorm:"size:64;not null;uniqueIndex"`
	ExpiresAt time.Time  `json:"-" gorm:"not null;index"`
	UsedAt    *time.Time `json:"-" gorm:"index"`
	CreatedAt time.Time  `json:"-" gorm:"not null;index"`
}
