package controllers

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fiber-app/models"
	"fiber-app/models/report_mailer"
	"fiber-app/services/notification_service"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const resetTokenTTL = 20 * time.Minute

type PasswordResetController struct{ DB *gorm.DB }

func (c *PasswordResetController) Request(ctx *fiber.Ctx) error {
	var input struct {
		Email string `json:"email"`
	}
	if ctx.BodyParser(&input) != nil {
		return passwordResetRequestAccepted(ctx)
	}
	email := strings.TrimSpace(input.Email)
	parsed, parseErr := mail.ParseAddress(email)
	if parseErr != nil || !strings.EqualFold(parsed.Address, email) {
		return passwordResetRequestAccepted(ctx)
	}

	var user models.User
	if err := c.DB.Where("email = ?", email).First(&user).Error; err != nil {
		return passwordResetRequestAccepted(ctx)
	}
	cutoff := time.Now().Add(-time.Hour)
	var recentRequests int64
	if c.DB.Model(&models.PasswordResetToken{}).Where("user_id = ? AND created_at > ?", user.ID, cutoff).Count(&recentRequests).Error != nil || recentRequests >= 3 {
		return passwordResetRequestAccepted(ctx)
	}

	var setting models.ForgotPasswordConfig
	if err := c.DB.First(&setting, 1).Error; err != nil {
		return passwordResetRequestAccepted(ctx)
	}
	var emailConfig report_mailer.EmailConfig
	if err := c.DB.Where("id = ? AND is_active = ?", setting.EmailConfigID, true).First(&emailConfig).Error; err != nil {
		return passwordResetRequestAccepted(ctx)
	}

	rawToken := make([]byte, 32)
	if _, err := rand.Read(rawToken); err != nil {
		return passwordResetRequestAccepted(ctx)
	}
	plainToken := base64.RawURLEncoding.EncodeToString(rawToken)
	hash := sha256.Sum256([]byte(plainToken))
	tokenRecord := models.PasswordResetToken{
		UserID: user.ID, TokenHash: hex.EncodeToString(hash[:]), ExpiresAt: time.Now().Add(resetTokenTTL), CreatedAt: time.Now(),
	}
	if err := c.DB.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		if err := tx.Model(&models.PasswordResetToken{}).Where("user_id = ? AND used_at IS NULL", user.ID).Update("used_at", now).Error; err != nil {
			return err
		}
		return tx.Create(&tokenRecord).Error
	}); err != nil {
		return passwordResetRequestAccepted(ctx)
	}

	origin := strings.TrimRight(ctx.Get("Origin"), "/")
	resetLink := fmt.Sprintf("%s/auth/reset-password#token=%s", origin, plainToken)
	// Avoid exposing account existence through SMTP response time. The reset
	// request is persisted before sending; failed delivery invalidates that token.
	db := c.DB
	go func() {
		if err := notification_service.SendPasswordResetEmail(emailConfig, user.Email, resetLink); err != nil {
			now := time.Now()
			db.Model(&models.PasswordResetToken{}).Where("id = ? AND used_at IS NULL", tokenRecord.ID).Update("used_at", now)
		}
	}()
	return passwordResetRequestAccepted(ctx)
}

func (c *PasswordResetController) Reset(ctx *fiber.Ctx) error {
	var input struct {
		Token       string `json:"token"`
		NewPassword string `json:"new_password"`
	}
	if err := ctx.BodyParser(&input); err != nil || input.Token == "" {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"message": "This reset link is invalid or has expired."})
	}
	if len([]byte(input.NewPassword)) < 12 || len([]byte(input.NewPassword)) > 72 {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"message": "Password must be between 12 and 72 bytes."})
	}
	hash := sha256.Sum256([]byte(input.Token))
	tokenHash := hex.EncodeToString(hash[:])
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(input.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"message": "We could not process the new password."})
	}
	now := time.Now()
	err = c.DB.Transaction(func(tx *gorm.DB) error {
		var token models.PasswordResetToken
		if err := tx.Where("token_hash = ? AND used_at IS NULL AND expires_at > ?", tokenHash, now).First(&token).Error; err != nil {
			return err
		}
		claim := tx.Model(&models.PasswordResetToken{}).Where("id = ? AND used_at IS NULL AND expires_at > ?", token.ID, now).Update("used_at", now)
		if claim.Error != nil {
			return claim.Error
		}
		if claim.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		update := tx.Model(&models.User{}).Where("id = ?", token.UserID).Update("password", string(passwordHash))
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		if err := tx.Model(&models.UserSession{}).Where("user_id = ? AND is_active = ?", token.UserID, true).Updates(map[string]interface{}{"is_active": false, "last_activity_at": now}).Error; err != nil {
			return err
		}
		return tx.Model(&models.LoginLog{}).Where("user_id = ? AND logout_at IS NULL", token.UserID).Update("logout_at", now).Error
	})
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"message": "We could not reset the password right now. Please try again."})
		}
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"message": "This reset link is invalid or has expired."})
	}
	return ctx.JSON(fiber.Map{"success": true, "message": "Your password has been updated. Sign in with your new password."})
}

func passwordResetRequestAccepted(ctx *fiber.Ctx) error {
	return ctx.Status(fiber.StatusAccepted).JSON(fiber.Map{"success": true, "message": "If the email matches an eligible account, reset instructions will be sent."})
}
