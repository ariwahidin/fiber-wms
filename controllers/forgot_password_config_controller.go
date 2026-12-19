package controllers

import (
	"errors"
	"fiber-app/models"
	"fiber-app/models/report_mailer"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type ForgotPasswordConfigController struct{ DB *gorm.DB }

func (c *ForgotPasswordConfigController) Get(ctx *fiber.Ctx) error {
	var setting models.ForgotPasswordConfig
	err := c.DB.First(&setting, 1).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ctx.JSON(fiber.Map{"success": true, "data": fiber.Map{"email_config_id": nil}})
	}
	if err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"message": "Failed to load forgot password email configuration"})
	}
	return ctx.JSON(fiber.Map{"success": true, "data": setting})
}

func (c *ForgotPasswordConfigController) Save(ctx *fiber.Ctx) error {
	var input struct {
		EmailConfigID uint `json:"email_config_id"`
	}
	if err := ctx.BodyParser(&input); err != nil || input.EmailConfigID == 0 {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"message": "Pilih konfigurasi email terlebih dahulu"})
	}
	var emailConfig report_mailer.EmailConfig
	if err := c.DB.Where("id = ? AND is_active = ?", input.EmailConfigID, true).First(&emailConfig).Error; err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"message": "Konfigurasi email tidak ditemukan atau nonaktif"})
	}
	userID, ok := ctx.Locals("userID").(float64)
	if !ok || userID <= 0 {
		return ctx.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"message": "Unauthorized"})
	}
	setting := models.ForgotPasswordConfig{ID: 1, EmailConfigID: input.EmailConfigID, UpdatedBy: uint(userID)}
	if err := c.DB.Save(&setting).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"message": "Failed to save forgot password email configuration"})
	}
	return ctx.JSON(fiber.Map{"success": true, "message": "Konfigurasi email forgot password berhasil disimpan", "data": setting})
}
