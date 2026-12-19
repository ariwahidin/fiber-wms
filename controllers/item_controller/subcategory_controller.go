package item_controller

import (
	"errors"
	"fmt"
	"strings"

	"fiber-app/models"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type SubCategoryController struct{ DB *gorm.DB }

type subCategoryInput struct {
	CategoryCode string `json:"category_code"`
	Name         string `json:"name"`
	Remarks      string `json:"remarks"`
}

func validateSubCategory(db *gorm.DB, categoryCode, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	categoryCode = strings.TrimSpace(categoryCode)
	if categoryCode == "" {
		return fmt.Errorf("Category is required when Sub Category is selected")
	}
	var category models.Category
	if err := db.Where("code = ?", categoryCode).First(&category).Error; err != nil {
		return fmt.Errorf("Category '%s' not found", categoryCode)
	}
	var count int64
	if err := db.Model(&models.SubCategory{}).Where("category_code = ? AND name = ?", categoryCode, name).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return fmt.Errorf("Sub Category '%s' is not configured for Category '%s'", name, categoryCode)
	}
	return nil
}

func (c *SubCategoryController) GetAll(ctx *fiber.Ctx) error {
	var items []models.SubCategory
	q := c.DB.Order("category_code ASC, name ASC")
	if code := strings.TrimSpace(ctx.Query("category_code")); code != "" {
		q = q.Where("category_code = ?", code)
	}
	if err := q.Find(&items).Error; err != nil {
		return ctx.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	return ctx.JSON(fiber.Map{"success": true, "data": items})
}

func (c *SubCategoryController) Create(ctx *fiber.Ctx) error {
	var in subCategoryInput
	if err := ctx.BodyParser(&in); err != nil {
		return ctx.Status(400).JSON(fiber.Map{"error": err.Error()})
	}
	in.CategoryCode, in.Name = strings.TrimSpace(in.CategoryCode), strings.TrimSpace(in.Name)
	if in.CategoryCode == "" || in.Name == "" {
		return ctx.Status(400).JSON(fiber.Map{"error": "Category and Sub Category name are required"})
	}
	var category models.Category
	if err := c.DB.Where("code = ?", in.CategoryCode).First(&category).Error; err != nil {
		return ctx.Status(400).JSON(fiber.Map{"error": "Category not found"})
	}
	var count int64
	c.DB.Model(&models.SubCategory{}).Where("category_code = ? AND name = ?", in.CategoryCode, in.Name).Count(&count)
	if count > 0 {
		return ctx.Status(400).JSON(fiber.Map{"error": "Sub Category already exists for this Category"})
	}
	userID := int(ctx.Locals("userID").(float64))
	item := models.SubCategory{CategoryCode: in.CategoryCode, Name: in.Name, Remarks: in.Remarks, CreatedBy: userID}
	if err := c.DB.Create(&item).Error; err != nil {
		return ctx.Status(400).JSON(fiber.Map{"error": err.Error()})
	}
	return ctx.Status(201).JSON(fiber.Map{"success": true, "data": item})
}

func (c *SubCategoryController) Update(ctx *fiber.Ctx) error {
	id, err := ctx.ParamsInt("id")
	if err != nil {
		return ctx.Status(400).JSON(fiber.Map{"error": "Invalid ID"})
	}
	var item models.SubCategory
	if err := c.DB.First(&item, id).Error; err != nil {
		return ctx.Status(404).JSON(fiber.Map{"error": "Sub Category not found"})
	}
	var in subCategoryInput
	if err := ctx.BodyParser(&in); err != nil {
		return ctx.Status(400).JSON(fiber.Map{"error": err.Error()})
	}
	in.CategoryCode, in.Name = strings.TrimSpace(in.CategoryCode), strings.TrimSpace(in.Name)
	var category models.Category
	if in.CategoryCode == "" || in.Name == "" || c.DB.Where("code = ?", in.CategoryCode).First(&category).Error != nil {
		return ctx.Status(400).JSON(fiber.Map{"error": "Valid Category and Sub Category name are required"})
	}
	var count int64
	if err := c.DB.Model(&models.SubCategory{}).Where("category_code = ? AND name = ? AND id <> ?", in.CategoryCode, in.Name, id).Count(&count).Error; err != nil {
		return ctx.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	if count > 0 {
		return ctx.Status(400).JSON(fiber.Map{"error": "Sub Category already exists for this Category"})
	}
	if item.Name != in.Name || item.CategoryCode != in.CategoryCode {
		var used int64
		if err := c.DB.Model(&models.Product{}).Where("category = ? AND sub_category = ?", item.CategoryCode, item.Name).Count(&used).Error; err != nil {
			return ctx.Status(500).JSON(fiber.Map{"error": err.Error()})
		}
		if used > 0 {
			return ctx.Status(400).JSON(fiber.Map{"error": "Sub Category is used by products; create a replacement and update products first"})
		}
	}
	item.CategoryCode, item.Name, item.Remarks = in.CategoryCode, in.Name, in.Remarks
	item.UpdatedBy = int(ctx.Locals("userID").(float64))
	if err := c.DB.Save(&item).Error; err != nil {
		return ctx.Status(400).JSON(fiber.Map{"error": err.Error()})
	}
	return ctx.JSON(fiber.Map{"success": true, "data": item})
}

func (c *SubCategoryController) Delete(ctx *fiber.Ctx) error {
	id, err := ctx.ParamsInt("id")
	if err != nil {
		return ctx.Status(400).JSON(fiber.Map{"error": "Invalid ID"})
	}
	var item models.SubCategory
	if err := c.DB.First(&item, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ctx.Status(404).JSON(fiber.Map{"error": "Sub Category not found"})
		}
		return ctx.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	var used int64
	if err := c.DB.Model(&models.Product{}).Where("category = ? AND sub_category = ?", item.CategoryCode, item.Name).Count(&used).Error; err != nil {
		return ctx.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	if used > 0 {
		return ctx.Status(400).JSON(fiber.Map{"error": "Sub Category is still used by existing products"})
	}
	if err := c.DB.Delete(&item).Error; err != nil {
		return ctx.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	return ctx.JSON(fiber.Map{"success": true})
}
