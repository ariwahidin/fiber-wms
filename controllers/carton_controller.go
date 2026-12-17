// package controllers

// import (
// 	"errors"
// 	"fiber-app/models"

// 	"github.com/gofiber/fiber/v2"
// 	"gorm.io/gorm"
// )

// type MasterCartonController struct {
// 	DB *gorm.DB
// }

// func NewMasterCartonController(db *gorm.DB) *MasterCartonController {
// 	return &MasterCartonController{DB: db}
// }

// func (c *MasterCartonController) Create(ctx *fiber.Ctx) error {
// 	var carton models.MasterCarton

// 	if err := ctx.BodyParser(&carton); err != nil {
// 		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
// 	}

// 	var userID uint
// 	userID = uint(ctx.Locals("userID").(float64))
// 	carton.CreatedBy = &userID

// 	// Calculate volume automatically
// 	carton.Volume = carton.Length * carton.Width * carton.Height

// 	if err := c.DB.Create(&carton).Error; err != nil {
// 		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
// 	}

// 	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
// 		"success": true,
// 		"message": "Master Carton created successfully",
// 		"data":    carton.ToResponse(),
// 	})
// }

// func (c *MasterCartonController) GetAll(ctx *fiber.Ctx) error {
// 	var cartons []models.MasterCarton
// 	if err := c.DB.Find(&cartons).Error; err != nil {
// 		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
// 	}

// 	// Convert to response format
// 	responses := make([]models.MasterCartonResponse, len(cartons))
// 	for i, carton := range cartons {
// 		responses[i] = carton.ToResponse()
// 	}

// 	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
// 		"success": true,
// 		"message": "Master Cartons found",
// 		"data":    responses,
// 	})
// }

// func (c *MasterCartonController) GetByID(ctx *fiber.Ctx) error {
// 	id, err := ctx.ParamsInt("id")
// 	if err != nil {
// 		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid ID"})
// 	}

// 	var carton models.MasterCarton
// 	if err := c.DB.First(&carton, id).Error; err != nil {
// 		if errors.Is(err, gorm.ErrRecordNotFound) {
// 			return ctx.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Master Carton not found"})
// 		}
// 		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
// 	}

// 	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
// 		"success": true,
// 		"message": "Master Carton found",
// 		"data":    carton.ToResponse(),
// 	})
// }

// func (c *MasterCartonController) Update(ctx *fiber.Ctx) error {
// 	id, err := ctx.ParamsInt("id")
// 	if err != nil {
// 		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid ID"})
// 	}

// 	var carton models.MasterCarton
// 	if err := ctx.BodyParser(&carton); err != nil {
// 		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
// 	}

// 	var userID uint
// 	userID = uint(ctx.Locals("userID").(float64))
// 	carton.UpdatedBy = &userID

// 	// Recalculate volume
// 	carton.Volume = carton.Length * carton.Width * carton.Height

// 	if err := c.DB.Model(&carton).Where("id = ?", id).Updates(carton).Error; err != nil {
// 		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
// 	}

// 	// Fetch updated data
// 	if err := c.DB.First(&carton, id).Error; err != nil {
// 		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
// 	}

// 	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
// 		"success": true,
// 		"message": "Master Carton updated successfully",
// 		"data":    carton.ToResponse(),
// 	})
// }

// func (c *MasterCartonController) Delete(ctx *fiber.Ctx) error {
// 	id, err := ctx.ParamsInt("id")
// 	if err != nil {
// 		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid ID"})
// 	}

// 	var carton models.MasterCarton
// 	if err := c.DB.Delete(&carton, id).Error; err != nil {
// 		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
// 	}

// 	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
// 		"success": true,
// 		"message": "Master Carton deleted successfully",
// 	})
// }

package controllers

import (
	"errors"
	"fiber-app/models"
	"fmt"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

type MasterCartonController struct {
	DB *gorm.DB
}

type cartonExcelValidationError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
	Row     int    `json:"row"`
}

type cartonExcelRowError struct {
	Row     int    `json:"row"`
	Message string `json:"message"`
	Detail  string `json:"detail"`
}

type cartonExcelRow struct {
	row    int
	carton models.MasterCarton
}

func NewMasterCartonController(db *gorm.DB) *MasterCartonController {
	return &MasterCartonController{DB: db}
}

func (c *MasterCartonController) CreateFromExcel(ctx *fiber.Ctx) error {
	file, err := ctx.FormFile("file")
	if err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "message": "No file uploaded or invalid file"})
	}
	if !strings.HasSuffix(strings.ToLower(file.Filename), ".xlsx") {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "message": "Invalid file format. Only .xlsx files are allowed"})
	}
	if file.Size > 10*1024*1024 {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "message": "File size exceeds maximum limit of 10MB"})
	}

	fh, err := file.Open()
	if err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to open uploaded file"})
	}
	defer fh.Close()

	xl, err := excelize.OpenReader(fh)
	if err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "message": "Failed to read Excel file"})
	}
	defer xl.Close()
	sheets := xl.GetSheetList()
	if len(sheets) == 0 {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "message": "Excel file contains no sheets"})
	}
	rows, err := xl.GetRows(sheets[0])
	if err != nil || len(rows) < 2 {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "message": "Excel file must contain a header row and at least one data row"})
	}

	indices := make(map[string]int)
	for i, header := range rows[0] {
		key := strings.ToLower(strings.NewReplacer(" ", "", "_", "", "-", "", "(", "", ")", "").Replace(strings.TrimSpace(header)))
		indices[key] = i
	}
	findColumn := func(names ...string) int {
		for _, name := range names {
			if index, ok := indices[name]; ok {
				return index
			}
		}
		return -1
	}
	codeIndex := findColumn("containercode", "cartoncode")
	nameIndex := findColumn("containername", "cartonname")
	if codeIndex < 0 || nameIndex < 0 {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false, "message": "Required columns Container Code and Container Name are missing",
		})
	}
	column := func(index int, row []string) string {
		if index < 0 || index >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[index])
	}
	parseNumber := func(value, field string, rowNo int, required bool) (float64, *cartonExcelValidationError) {
		if value == "" && !required {
			return 0, nil
		}
		number, parseErr := strconv.ParseFloat(value, 64)
		if parseErr != nil {
			return 0, &cartonExcelValidationError{Field: field, Message: "Must be a valid number", Row: rowNo}
		}
		return number, nil
	}
	parseBool := func(value string, defaultValue bool, field string, rowNo int) (bool, *cartonExcelValidationError) {
		if strings.TrimSpace(value) == "" {
			return defaultValue, nil
		}
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "true", "yes", "1":
			return true, nil
		case "false", "no", "0":
			return false, nil
		default:
			return false, &cartonExcelValidationError{Field: field, Message: "Must be TRUE/FALSE, YES/NO, or 1/0", Row: rowNo}
		}
	}

	lengthIndex := findColumn("lengthcm", "length")
	widthIndex := findColumn("widthcm", "width")
	heightIndex := findColumn("heightcm", "height")
	missingColumns := make([]cartonExcelValidationError, 0)
	for _, requiredColumn := range []struct {
		index int
		name  string
	}{{lengthIndex, "Length"}, {widthIndex, "Width"}, {heightIndex, "Height"}} {
		if requiredColumn.index < 0 {
			missingColumns = append(missingColumns, cartonExcelValidationError{Field: requiredColumn.name, Message: "Column is required", Row: 1})
		}
	}
	if len(missingColumns) > 0 {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "message": "Required dimension columns are missing", "validation_errors": missingColumns})
	}
	maxWeightIndex := findColumn("maxweightkg", "maxweight")
	tareWeightIndex := findColumn("tareweightkg", "tareweight")
	descriptionIndex := findColumn("description")
	materialIndex := findColumn("material")
	colorIndex := findColumn("color")
	defaultIndex := findColumn("isdefault", "default")
	activeIndex := findColumn("isactive", "active")

	parsed := make([]cartonExcelRow, 0, len(rows)-1)
	validationErrors := make([]cartonExcelValidationError, 0)
	seenCodes := make(map[string]int)
	for rowIndex := 1; rowIndex < len(rows); rowIndex++ {
		row := rows[rowIndex]
		rowNo := rowIndex + 1
		if strings.TrimSpace(strings.Join(row, "")) == "" {
			continue
		}
		carton := models.MasterCarton{
			CartonCode:  strings.ToUpper(column(codeIndex, row)),
			CartonName:  column(nameIndex, row),
			Description: column(descriptionIndex, row),
			Material:    column(materialIndex, row),
			Color:       column(colorIndex, row),
			IsDefault:   false,
			IsActive:    true,
		}
		if carton.CartonCode == "" {
			validationErrors = append(validationErrors, cartonExcelValidationError{Field: "Container Code", Message: "Is required", Row: rowNo})
		}
		if carton.CartonName == "" {
			validationErrors = append(validationErrors, cartonExcelValidationError{Field: "Container Name", Message: "Is required", Row: rowNo})
		}
		if carton.CartonCode != "" {
			if firstRow, exists := seenCodes[carton.CartonCode]; exists {
				validationErrors = append(validationErrors, cartonExcelValidationError{Field: "Container Code", Message: fmt.Sprintf("Duplicates row %d", firstRow), Row: rowNo})
			} else {
				seenCodes[carton.CartonCode] = rowNo
			}
		}
		for _, numericField := range []struct {
			index    int
			name     string
			required bool
			target   *float64
		}{
			{lengthIndex, "Length", true, &carton.Length},
			{widthIndex, "Width", true, &carton.Width},
			{heightIndex, "Height", true, &carton.Height},
			{maxWeightIndex, "Max Weight", false, &carton.MaxWeight},
			{tareWeightIndex, "Tare Weight", false, &carton.TareWeight},
		} {
			value, valueErr := parseNumber(column(numericField.index, row), numericField.name, rowNo, numericField.required)
			if valueErr != nil {
				validationErrors = append(validationErrors, *valueErr)
				continue
			}
			*numericField.target = value
			if numericField.required && value <= 0 {
				validationErrors = append(validationErrors, cartonExcelValidationError{Field: numericField.name, Message: "Must be greater than zero", Row: rowNo})
			} else if !numericField.required && value < 0 {
				validationErrors = append(validationErrors, cartonExcelValidationError{Field: numericField.name, Message: "Must be zero or greater", Row: rowNo})
			}
		}
		isDefault, boolValidationErr := parseBool(column(defaultIndex, row), false, "Is Default", rowNo)
		carton.IsDefault = isDefault
		if boolValidationErr != nil {
			validationErrors = append(validationErrors, *boolValidationErr)
		}
		isActive, boolValidationErr := parseBool(column(activeIndex, row), true, "Is Active", rowNo)
		carton.IsActive = isActive
		if boolValidationErr != nil {
			validationErrors = append(validationErrors, *boolValidationErr)
		}
		parsed = append(parsed, cartonExcelRow{row: rowNo, carton: carton})
	}
	if len(validationErrors) > 0 {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false, "message": fmt.Sprintf("Validation failed with %d errors", len(validationErrors)),
			"total_rows": len(parsed), "validation_errors": validationErrors,
		})
	}
	if len(parsed) == 0 {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "message": "No container rows found in Excel file"})
	}

	userIDValue := ctx.Locals("userID")
	userID, ok := userIDValue.(float64)
	if !ok {
		return ctx.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"success": false, "message": "Invalid user session"})
	}
	uid := uint(userID)
	tx := c.DB.Begin()
	if tx.Error != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to start database transaction"})
	}
	created := make([]string, 0)
	updated := make([]string, 0)
	for _, record := range parsed {
		var existing models.MasterCarton
		findErr := tx.Where("carton_code = ?", record.carton.CartonCode).First(&existing).Error
		if findErr != nil && !errors.Is(findErr, gorm.ErrRecordNotFound) {
			tx.Rollback()
			return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to check existing container", "errors": []cartonExcelRowError{{Row: record.row, Message: "Database Read Error", Detail: findErr.Error()}}})
		}
		if errors.Is(findErr, gorm.ErrRecordNotFound) {
			record.carton.CreatedBy = &uid
			if err := tx.Create(&record.carton).Error; err != nil {
				tx.Rollback()
				return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to create container", "errors": []cartonExcelRowError{{Row: record.row, Message: "Database Insert Error", Detail: err.Error()}}})
			}
			created = append(created, record.carton.CartonCode)
			continue
		}
		updates := map[string]interface{}{
			"carton_name": record.carton.CartonName, "description": record.carton.Description,
			"length": record.carton.Length, "width": record.carton.Width, "height": record.carton.Height,
			"max_weight": record.carton.MaxWeight, "tare_weight": record.carton.TareWeight,
			"volume":   record.carton.Length * record.carton.Width * record.carton.Height,
			"material": record.carton.Material, "color": record.carton.Color,
			"is_default": record.carton.IsDefault, "is_active": record.carton.IsActive,
			"updated_by": uid,
		}
		if err := tx.Model(&existing).Updates(updates).Error; err != nil {
			tx.Rollback()
			return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to update container", "errors": []cartonExcelRowError{{Row: record.row, Message: "Database Update Error", Detail: err.Error()}}})
		}
		updated = append(updated, record.carton.CartonCode)
	}
	if err := tx.Commit().Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to commit transaction", "errors": []cartonExcelRowError{{Row: 0, Message: "Transaction Commit Error", Detail: err.Error()}}})
	}
	return ctx.JSON(fiber.Map{
		"success": true, "message": fmt.Sprintf("Successfully processed %d containers (%d created, %d updated)", len(parsed), len(created), len(updated)),
		"total_rows": len(parsed), "created_count": len(created), "updated_count": len(updated),
		"created_containers": created, "updated_containers": updated,
	})
}

func (c *MasterCartonController) ExportToExcel(ctx *fiber.Ctx) error {
	var cartons []models.MasterCarton
	if err := c.DB.Order("carton_code ASC").Find(&cartons).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to fetch containers", "error": err.Error()})
	}

	f := excelize.NewFile()
	defer f.Close()
	sheet := "Container Data"
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to prepare Excel sheet"})
	}
	headers := []string{"Container Code", "Container Name", "Description", "Length (cm)", "Width (cm)", "Height (cm)", "Max Weight (kg)", "Tare Weight (kg)", "Volume (cm³)", "Material", "Color", "Is Default", "Is Active"}
	for i, header := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		if err := f.SetCellValue(sheet, cell, header); err != nil {
			return err
		}
	}
	for i, carton := range cartons {
		values := []interface{}{carton.CartonCode, carton.CartonName, carton.Description, carton.Length, carton.Width, carton.Height, carton.MaxWeight, carton.TareWeight, carton.Volume, carton.Material, carton.Color, carton.IsDefault, carton.IsActive}
		for col, value := range values {
			cell, _ := excelize.CoordinatesToCellName(col+1, i+2)
			if err := f.SetCellValue(sheet, cell, value); err != nil {
				return err
			}
		}
	}
	for col := 1; col <= len(headers); col++ {
		name, _ := excelize.ColumnNumberToName(col)
		_ = f.SetColWidth(sheet, name, name, 20)
	}
	style, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "FFFFFF"}, Fill: excelize.Fill{Type: "pattern", Color: []string{"059669"}, Pattern: 1}, Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"}})
	if err == nil {
		_ = f.SetCellStyle(sheet, "A1", "M1", style)
	}
	_ = f.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	ctx.Set(fiber.HeaderContentType, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	ctx.Set(fiber.HeaderContentDisposition, `attachment; filename="Container_Export.xlsx"`)
	return f.Write(ctx.Response().BodyWriter())
}

func (c *MasterCartonController) Create(ctx *fiber.Ctx) error {
	var carton models.MasterCarton

	if err := ctx.BodyParser(&carton); err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	// Validate unique combination of Length, Width, Height, CartonCode
	var existingCarton models.MasterCarton
	if err := c.DB.Where("length = ? AND width = ? AND height = ? AND carton_code = ?",
		carton.Length, carton.Width, carton.Height, carton.CartonCode).First(&existingCarton).Error; err == nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "Master Carton with the same Length, Width, Height, and Carton Code already exists",
		})
	}

	var userID uint
	userID = uint(ctx.Locals("userID").(float64))
	carton.CreatedBy = &userID

	// Calculate volume automatically
	carton.Volume = carton.Length * carton.Width * carton.Height

	if err := c.DB.Create(&carton).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true,
		"message": "Master Carton created successfully",
		"data":    carton.ToResponse(),
	})
}

func (c *MasterCartonController) GetAll(ctx *fiber.Ctx) error {
	var cartons []models.MasterCarton
	if err := c.DB.Find(&cartons).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	// Convert to response format
	responses := make([]models.MasterCartonResponse, len(cartons))
	for i, carton := range cartons {
		responses[i] = carton.ToResponse()
	}

	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true,
		"message": "Master Cartons found",
		"data":    responses,
	})
}

func (c *MasterCartonController) GetByID(ctx *fiber.Ctx) error {
	id, err := ctx.ParamsInt("id")
	if err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid ID"})
	}

	var carton models.MasterCarton
	if err := c.DB.First(&carton, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ctx.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Master Carton not found"})
		}
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true,
		"message": "Master Carton found",
		"data":    carton.ToResponse(),
	})
}

func (c *MasterCartonController) Update(ctx *fiber.Ctx) error {
	id, err := ctx.ParamsInt("id")
	if err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid ID"})
	}

	var carton models.MasterCarton
	if err := ctx.BodyParser(&carton); err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	// Validate unique combination (excluding current record)
	var existingCarton models.MasterCarton
	if err := c.DB.Where("length = ? AND width = ? AND height = ? AND carton_code = ? AND id != ?",
		carton.Length, carton.Width, carton.Height, carton.CartonCode, id).First(&existingCarton).Error; err == nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "Master Carton with the same Length, Width, Height, and Carton Code already exists",
		})
	}

	var userID uint
	userID = uint(ctx.Locals("userID").(float64))
	carton.UpdatedBy = &userID

	// Recalculate volume
	carton.Volume = carton.Length * carton.Width * carton.Height

	if err := c.DB.Model(&carton).Where("id = ?", id).Updates(carton).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	// Fetch updated data
	if err := c.DB.First(&carton, id).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true,
		"message": "Master Carton updated successfully",
		"data":    carton.ToResponse(),
	})
}

func (c *MasterCartonController) Delete(ctx *fiber.Ctx) error {
	id, err := ctx.ParamsInt("id")
	if err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid ID"})
	}

	var carton models.MasterCarton
	if err := c.DB.Delete(&carton, id).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true,
		"message": "Master Carton deleted successfully",
	})
}
