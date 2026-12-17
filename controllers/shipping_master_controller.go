package controllers

import (
	"strings"

	"fiber-app/config"
	"fiber-app/database"
	"fiber-app/middleware"
	"fiber-app/models"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type shippingMasterController struct{ DB *gorm.DB }

func SetupShippingMasterRoutes(app *fiber.App) {
	for _, resource := range []string{"cities", "service-moda", "service-types", "charge-uoms"} {
		controller := &shippingMasterController{}
		group := app.Group(config.MAIN_ROUTES+"/"+resource, middleware.AuthMiddleware)
		group.Use(database.InjectDBMiddleware(controller))
		group.Get("/", controller.List(resource))
		group.Post("/", controller.Create(resource))
		group.Put("/:id", controller.Update(resource))
		group.Delete("/:id", controller.Delete(resource))
	}
}

func (c *shippingMasterController) model(resource string) interface{} {
	switch resource {
	case "cities":
		return &models.City{}
	case "service-moda":
		return &models.ServiceModa{}
	case "service-types":
		return &models.ServiceType{}
	default:
		return &models.ChargeUom{}
	}
}

func (c *shippingMasterController) List(resource string) fiber.Handler {
	return func(ctx *fiber.Ctx) error {
		var rows interface{}
		switch resource {
		case "cities":
			rows = &[]models.City{}
		case "service-moda":
			rows = &[]models.ServiceModa{}
		case "service-types":
			rows = &[]models.ServiceType{}
		default:
			rows = &[]models.ChargeUom{}
		}
		query := c.DB.Order("code ASC")
		if ctx.Query("active_only") == "true" {
			query = query.Where("is_active = ?", true)
		}
		if err := query.Find(rows).Error; err != nil {
			return ctx.Status(500).JSON(fiber.Map{"success": false, "message": err.Error()})
		}
		return ctx.JSON(fiber.Map{"success": true, "data": rows})
	}
}

func (c *shippingMasterController) Create(resource string) fiber.Handler {
	return func(ctx *fiber.Ctx) error {
		row := c.model(resource)
		if err := ctx.BodyParser(row); err != nil {
			return ctx.Status(400).JSON(fiber.Map{"success": false, "message": "Invalid master data", "error": err.Error()})
		}
		normalizeShippingMaster(row)
		if err := validateShippingMaster(row); err != nil {
			return ctx.Status(400).JSON(fiber.Map{"success": false, "message": err.Error()})
		}
		if err := c.DB.Create(row).Error; err != nil {
			return ctx.Status(400).JSON(fiber.Map{"success": false, "message": "Could not create master data", "error": err.Error()})
		}
		return ctx.Status(201).JSON(fiber.Map{"success": true, "data": row})
	}
}

func (c *shippingMasterController) Update(resource string) fiber.Handler {
	return func(ctx *fiber.Ctx) error {
		row := c.model(resource)
		if err := ctx.BodyParser(row); err != nil {
			return ctx.Status(400).JSON(fiber.Map{"success": false, "message": "Invalid master data", "error": err.Error()})
		}
		id, err := ctx.ParamsInt("id")
		if err != nil {
			return ctx.Status(400).JSON(fiber.Map{"success": false, "message": "Invalid ID"})
		}
		normalizeShippingMaster(row)
		if err := validateShippingMaster(row); err != nil {
			return ctx.Status(400).JSON(fiber.Map{"success": false, "message": err.Error()})
		}
		fields := []string{"code", "name", "is_active", "updated_by"}
		if resource == "cities" {
			fields = append(fields, "province")
		}
		result := c.DB.Model(row).Where("id = ?", id).Select(fields).Updates(row)
		if result.Error != nil {
			return ctx.Status(400).JSON(fiber.Map{"success": false, "message": "Could not update master data", "error": result.Error.Error()})
		}
		if result.RowsAffected == 0 {
			return ctx.Status(404).JSON(fiber.Map{"success": false, "message": "Master data not found"})
		}
		return ctx.JSON(fiber.Map{"success": true, "data": row})
	}
}

func validateShippingMaster(row interface{}) error {
	switch v := row.(type) {
	case *models.City:
		if v.Code == "" || v.Name == "" {
			return fiber.NewError(fiber.StatusBadRequest, "City code and name are required")
		}
	case *models.ServiceModa:
		if v.Code == "" || v.Name == "" {
			return fiber.NewError(fiber.StatusBadRequest, "Service moda code and name are required")
		}
	case *models.ServiceType:
		if v.Code == "" || v.Name == "" {
			return fiber.NewError(fiber.StatusBadRequest, "Service type code and name are required")
		}
	case *models.ChargeUom:
		if v.Code == "" || v.Name == "" {
			return fiber.NewError(fiber.StatusBadRequest, "Charge UOM code and name are required")
		}
	}
	return nil
}

func (c *shippingMasterController) Delete(resource string) fiber.Handler {
	return func(ctx *fiber.Ctx) error {
		id, err := ctx.ParamsInt("id")
		if err != nil {
			return ctx.Status(400).JSON(fiber.Map{"success": false, "message": "Invalid ID"})
		}
		result := c.DB.Delete(c.model(resource), id)
		if result.Error != nil {
			return ctx.Status(400).JSON(fiber.Map{"success": false, "message": "Could not delete master data", "error": result.Error.Error()})
		}
		if result.RowsAffected == 0 {
			return ctx.Status(404).JSON(fiber.Map{"success": false, "message": "Master data not found"})
		}
		return ctx.JSON(fiber.Map{"success": true, "message": "Master data deleted"})
	}
}

func normalizeShippingMaster(row interface{}) {
	upper := func(v string) string { return strings.ToUpper(strings.TrimSpace(v)) }
	switch v := row.(type) {
	case *models.City:
		v.Code, v.Name, v.Province = upper(v.Code), upper(v.Name), upper(v.Province)
	case *models.ServiceModa:
		v.Code, v.Name = upper(v.Code), upper(v.Name)
	case *models.ServiceType:
		v.Code, v.Name = upper(v.Code), upper(v.Name)
	case *models.ChargeUom:
		v.Code, v.Name = upper(v.Code), upper(v.Name)
	}
}
