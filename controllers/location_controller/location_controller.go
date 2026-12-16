package location_controller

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

type ExcelRowError struct {
	Row     int    `json:"row"`
	Message string `json:"message"`
	Detail  string `json:"detail"`
}

type ValidationError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
	Row     int    `json:"row"`
}

type LocationController struct {
	DB *gorm.DB
}

func NewLocationController(DB *gorm.DB) *LocationController {
	return &LocationController{DB: DB}
}

// CREATE
func (lc *LocationController) CreateLocation(ctx *fiber.Ctx) error {
	userID := int(ctx.Locals("userID").(float64))

	var location models.Location
	if err := ctx.BodyParser(&location); err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid input"})
	}

	location.LocationCode = location.Row + location.Bay + location.Level + location.Bin

	warehouse := models.Warehouse{}
	if err := lc.DB.First(&warehouse, "code = ?", location.WhsCode).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	location.WhsCode = warehouse.Code

	// Owner wajib ada
	if location.OwnerCode == "" {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Owner code is required"})
	}
	owner := models.Owner{}
	if err := lc.DB.First(&owner, "code = ?", location.OwnerCode).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Owner not found"})
		}
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	location.OwnerCode = owner.Code

	bayInt, err := strconv.Atoi(location.Bay)
	if err != nil {
		location.Area = "Unknown"
	} else {
		if bayInt%2 != 0 {
			location.Area = "ganjil"
		} else {
			location.Area = "genap"
		}
	}

	location.CreatedBy = userID
	location.UpdatedBy = userID

	if err := lc.DB.Create(&location).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return ctx.Status(fiber.StatusCreated).JSON(fiber.Map{
		"success": true,
		"message": "Location created successfully",
		"data":    location,
	})
}

// READ ALL
// func (lc *LocationController) GetAllLocations(ctx *fiber.Ctx) error {
// 	var locations []models.Location
// 	if err := lc.DB.Find(&locations).Error; err != nil {
// 		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
// 	}
// 	return ctx.JSON(fiber.Map{
// 		"success": true,
// 		"data":    locations,
// 	})
// }

// READ ALL
func (lc *LocationController) GetAllLocations(ctx *fiber.Ctx) error {
	var locations []models.Location

	query := lc.DB
	if ownerCode := ctx.Query("owner_code"); ownerCode != "" {
		query = query.Where("owner_code = ?", ownerCode)
	}

	if err := query.Find(&locations).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return ctx.JSON(fiber.Map{
		"success": true,
		"data":    locations,
	})
}

// READ BY ID
func (lc *LocationController) GetLocationByID(ctx *fiber.Ctx) error {
	id := ctx.Params("id")
	var location models.Location

	if err := lc.DB.First(&location, id).Error; err != nil {
		return ctx.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Location not found"})
	}

	return ctx.JSON(fiber.Map{
		"success": true,
		"data":    location,
	})
}

// UPDATE
func (lc *LocationController) UpdateLocation(ctx *fiber.Ctx) error {
	id := ctx.Params("id")
	userID := int(ctx.Locals("userID").(float64))

	var location models.Location
	if err := lc.DB.First(&location, id).Error; err != nil {
		return ctx.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Location not found"})
	}

	var input models.Location
	if err := ctx.BodyParser(&input); err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid input"})
	}

	if input.OwnerCode == "" {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Owner code is required"})
	}
	owner := models.Owner{}
	if err := lc.DB.First(&owner, "code = ?", input.OwnerCode).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Owner not found"})
		}
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	bayInt, err := strconv.Atoi(location.Bay)
	if err != nil {
		location.Area = "Unknown"
	} else {
		if bayInt%2 != 0 {
			location.Area = "ganjil"
		} else {
			location.Area = "genap"
		}
	}

	location.WhsCode = input.WhsCode
	location.OwnerCode = owner.Code
	location.LocationCode = input.Row + input.Bay + input.Level + input.Bin
	location.Row = input.Row
	location.Bay = input.Bay
	location.Level = input.Level
	location.Bin = input.Bin
	location.IsActive = input.IsActive
	location.IsPickable = input.IsPickable
	location.UpdatedBy = userID

	if err := lc.DB.Save(&location).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	return ctx.JSON(fiber.Map{
		"success": true,
		"message": "Location updated successfully",
		"data":    location,
	})
}

// DELETE
func (lc *LocationController) DeleteLocation(ctx *fiber.Ctx) error {
	id := ctx.Params("id")
	userID := int(ctx.Locals("userID").(float64))

	var location models.Location
	if err := lc.DB.First(&location, id).Error; err != nil {
		return ctx.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Location not found"})
	}

	location.DeletedBy = userID
	if err := lc.DB.Save(&location).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	if err := lc.DB.Delete(&location).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	return ctx.JSON(fiber.Map{
		"success": true,
		"message": "Location deleted successfully",
	})
}

//====================================================================
// BEGIN CREATE LOCATION FROM EXCEL
//====================================================================

type ExcelLocationUploadResponse struct {
	Success          bool              `json:"success"`
	Message          string            `json:"message"`
	TotalRows        int               `json:"total_rows"`
	SuccessCount     int               `json:"success_count"`
	CreatedCount     int               `json:"created_count"`
	UpdatedCount     int               `json:"updated_count"`
	FailedCount      int               `json:"failed_count"`
	CreatedLocations []string          `json:"created_locations,omitempty"`
	UpdatedLocations []string          `json:"updated_locations,omitempty"`
	Errors           []ExcelRowError   `json:"errors,omitempty"`
	ValidationErrors []ValidationError `json:"validation_errors,omitempty"`
}

type ExcelLocationDetail struct {
	LocationCode string
	WhsCode      string
	OwnerCode    string
	IsActive     bool
	IsPickable   bool
	Row          int
}

// Upload Excel melakukan upsert berdasarkan Location Code.
// Location yang belum ada dibuat; yang sudah ada diperbarui.
func (lc *LocationController) CreateLocationFromExcel(ctx *fiber.Ctx) error {
	file, err := ctx.FormFile("file")
	if err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(ExcelLocationUploadResponse{
			Success: false, Message: "No file uploaded or invalid file",
			Errors: []ExcelRowError{{Row: 0, Message: "File Error", Detail: err.Error()}},
		})
	}

	// excelize membaca format .xlsx; jangan mengiklankan dukungan .xls yang tidak dapat diproses.
	if !strings.HasSuffix(strings.ToLower(file.Filename), ".xlsx") {
		return ctx.Status(fiber.StatusBadRequest).JSON(ExcelLocationUploadResponse{
			Success: false, Message: "Invalid file format. Only .xlsx files are allowed",
		})
	}
	if file.Size > 10*1024*1024 {
		return ctx.Status(fiber.StatusBadRequest).JSON(ExcelLocationUploadResponse{
			Success: false, Message: "File size exceeds maximum limit of 10MB",
		})
	}

	fh, err := file.Open()
	if err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(ExcelLocationUploadResponse{
			Success: false, Message: "Failed to open uploaded file",
			Errors: []ExcelRowError{{Row: 0, Message: "File Processing Error", Detail: err.Error()}},
		})
	}
	defer fh.Close()

	xl, err := excelize.OpenReader(fh)
	if err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(ExcelLocationUploadResponse{
			Success: false, Message: "Failed to read Excel file",
			Errors: []ExcelRowError{{Row: 0, Message: "Excel Read Error", Detail: err.Error()}},
		})
	}
	defer xl.Close()

	sheets := xl.GetSheetList()
	if len(sheets) == 0 {
		return ctx.Status(fiber.StatusBadRequest).JSON(ExcelLocationUploadResponse{Success: false, Message: "Excel file contains no sheets"})
	}
	rows, err := xl.GetRows(sheets[0])
	if err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(ExcelLocationUploadResponse{Success: false, Message: "Failed to read rows from Excel"})
	}
	if len(rows) < 2 {
		return ctx.Status(fiber.StatusBadRequest).JSON(ExcelLocationUploadResponse{Success: false, Message: "Excel file must contain a header row and at least one data row"})
	}

	details, validationErrors := parseLocationDetailsFromExcel(rows)
	if len(validationErrors) > 0 {
		return ctx.Status(fiber.StatusBadRequest).JSON(ExcelLocationUploadResponse{
			Success: false, Message: fmt.Sprintf("Validation failed with %d errors", len(validationErrors)),
			TotalRows: len(rows) - 1, ValidationErrors: validationErrors,
		})
	}
	if len(details) == 0 {
		return ctx.Status(fiber.StatusBadRequest).JSON(ExcelLocationUploadResponse{Success: false, Message: "No valid locations found in Excel file", TotalRows: len(rows) - 1})
	}
	if errs := lc.checkDuplicateLocations(details); len(errs) > 0 {
		return ctx.Status(fiber.StatusBadRequest).JSON(ExcelLocationUploadResponse{
			Success: false, Message: "Duplicate location codes found in Excel file", TotalRows: len(details), ValidationErrors: errs,
		})
	}

	userIDValue := ctx.Locals("userID")
	userID, ok := userIDValue.(float64)
	if !ok {
		return ctx.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"success": false, "message": "Invalid user session"})
	}
	uid := int(userID)

	tx := lc.DB.Begin()
	if tx.Error != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(ExcelLocationUploadResponse{Success: false, Message: "Failed to start database transaction", Errors: []ExcelRowError{{Row: 0, Message: "Transaction Error", Detail: tx.Error.Error()}}})
	}
	rollback := func(status int, response ExcelLocationUploadResponse) error {
		tx.Rollback()
		return ctx.Status(status).JSON(response)
	}

	if errs := lc.validateWarehouses(tx, details); len(errs) > 0 {
		return rollback(fiber.StatusBadRequest, ExcelLocationUploadResponse{Success: false, Message: "Warehouse validation failed", TotalRows: len(details), ValidationErrors: errs})
	}
	if errs := lc.validateOwners(tx, details); len(errs) > 0 {
		return rollback(fiber.StatusBadRequest, ExcelLocationUploadResponse{Success: false, Message: "Owner validation failed", TotalRows: len(details), ValidationErrors: errs})
	}

	created := make([]string, 0)
	updated := make([]string, 0)
	for _, d := range details {
		// RRBBLLNN: Row 0-1, Bay 2-3, Level 4-5, Bin 6-7.
		rowCode, bay, level, bin := d.LocationCode[0:2], d.LocationCode[2:4], d.LocationCode[4:6], d.LocationCode[6:8]
		area := "Unknown"
		if bayNo, convErr := strconv.Atoi(bay); convErr == nil {
			if bayNo%2 == 0 {
				area = "genap"
			} else {
				area = "ganjil"
			}
		}

		var existing models.Location
		err := tx.Where("location_code = ?", d.LocationCode).First(&existing).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return rollback(fiber.StatusInternalServerError, ExcelLocationUploadResponse{Success: false, Message: "Failed to check existing location", Errors: []ExcelRowError{{Row: d.Row, Message: "Database Read Error", Detail: err.Error()}}})
		}

		if errors.Is(err, gorm.ErrRecordNotFound) {
			location := models.Location{
				LocationCode: d.LocationCode, WhsCode: d.WhsCode, OwnerCode: d.OwnerCode,
				Row: rowCode, Bay: bay, Level: level, Bin: bin, Area: area,
				IsActive: d.IsActive, IsPickable: d.IsPickable, CreatedBy: uid, UpdatedBy: uid,
			}
			if err := tx.Create(&location).Error; err != nil {
				return rollback(fiber.StatusInternalServerError, ExcelLocationUploadResponse{Success: false, Message: "Failed to create location", Errors: []ExcelRowError{{Row: d.Row, Message: "Database Insert Error", Detail: err.Error()}}})
			}
			created = append(created, d.LocationCode)
		} else {
			updates := map[string]interface{}{
				"whs_code": d.WhsCode, "owner_code": d.OwnerCode,
				"row": rowCode, "bay": bay, "level": level, "bin": bin, "area": area,
				"is_active": d.IsActive, "is_pickable": d.IsPickable, "updated_by": uid,
			}
			if err := tx.Model(&existing).Updates(updates).Error; err != nil {
				return rollback(fiber.StatusInternalServerError, ExcelLocationUploadResponse{Success: false, Message: "Failed to update location", Errors: []ExcelRowError{{Row: d.Row, Message: "Database Update Error", Detail: err.Error()}}})
			}
			updated = append(updated, d.LocationCode)
		}
	}

	if err := tx.Commit().Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(ExcelLocationUploadResponse{Success: false, Message: "Failed to commit transaction", Errors: []ExcelRowError{{Row: 0, Message: "Transaction Commit Error", Detail: err.Error()}}})
	}

	totalSuccess := len(created) + len(updated)
	return ctx.JSON(ExcelLocationUploadResponse{
		Success: true, Message: fmt.Sprintf("Successfully processed %d locations (%d created, %d updated)", totalSuccess, len(created), len(updated)),
		TotalRows: len(details), SuccessCount: totalSuccess, CreatedCount: len(created), UpdatedCount: len(updated),
		FailedCount: 0, CreatedLocations: created, UpdatedLocations: updated,
	})
}

// Export memakai susunan kolom yang sama dengan template upload.
func (lc *LocationController) ExportLocationsToExcel(ctx *fiber.Ctx) error {
	var locations []models.Location
	if err := lc.DB.Order("location_code ASC").Find(&locations).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to fetch locations", "error": err.Error()})
	}

	f := excelize.NewFile()
	defer f.Close()
	sheet := "Location Template"
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to prepare Excel sheet"})
	}
	headers := []string{"Location Code", "Warehouse Code", "Owner Code", "Is Active", "Is Pickable"}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		if err := f.SetCellValue(sheet, cell, h); err != nil {
			return err
		}
	}
	for i, loc := range locations {
		rowNo := i + 2
		values := []interface{}{loc.LocationCode, loc.WhsCode, loc.OwnerCode, loc.IsActive, loc.IsPickable}
		for col, value := range values {
			cell, _ := excelize.CoordinatesToCellName(col+1, rowNo)
			if err := f.SetCellValue(sheet, cell, value); err != nil {
				return err
			}
		}
	}
	for col, width := range []float64{22, 20, 20, 14, 16} {
		name, _ := excelize.ColumnNumberToName(col + 1)
		_ = f.SetColWidth(sheet, name, name, width)
	}
	style, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "FFFFFF"}, Fill: excelize.Fill{Type: "pattern", Color: []string{"059669"}, Pattern: 1}, Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"}})
	if err == nil {
		_ = f.SetCellStyle(sheet, "A1", "E1", style)
	}
	_ = f.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})

	ctx.Set(fiber.HeaderContentType, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	ctx.Set(fiber.HeaderContentDisposition, `attachment; filename="Location_Export.xlsx"`)
	return f.Write(ctx.Response().BodyWriter())
}

func parseLocationDetailsFromExcel(rows [][]string) ([]ExcelLocationDetail, []ValidationError) {
	details := make([]ExcelLocationDetail, 0, len(rows)-1)
	validationErrors := make([]ValidationError, 0)
	if len(rows) < 2 {
		return details, validationErrors
	}

	// Header-based mapping, with legacy positional fallback for the first three columns.
	indices := map[string]int{}
	for i, h := range rows[0] {
		key := strings.ToLower(strings.NewReplacer(" ", "", "_", "", "-", "").Replace(strings.TrimSpace(h)))
		indices[key] = i
	}
	index := func(names []string, fallback int) int {
		for _, name := range names {
			if v, ok := indices[name]; ok {
				return v
			}
		}
		return fallback
	}
	locIdx := index([]string{"locationcode"}, 0)
	whsIdx := index([]string{"warehousecode", "whscode"}, 1)
	ownerIdx := index([]string{"ownercode"}, 2)
	activeIdx := index([]string{"isactive"}, -1)
	pickableIdx := index([]string{"ispickable"}, -1)

	for i := 1; i < len(rows); i++ {
		r := rows[i]
		if strings.TrimSpace(getCellx(r, locIdx)) == "" && strings.TrimSpace(getCellx(r, whsIdx)) == "" && strings.TrimSpace(getCellx(r, ownerIdx)) == "" {
			continue
		}
		d := ExcelLocationDetail{Row: i + 1, LocationCode: strings.ToUpper(getCellx(r, locIdx)), WhsCode: strings.ToUpper(getCellx(r, whsIdx)), OwnerCode: strings.ToUpper(getCellx(r, ownerIdx)), IsActive: true, IsPickable: true}
		rowHasError := false
		if d.LocationCode == "" {
			validationErrors = append(validationErrors, ValidationError{Field: "LocationCode", Message: "Location code cannot be empty", Row: d.Row})
			rowHasError = true
		}
		if d.WhsCode == "" {
			validationErrors = append(validationErrors, ValidationError{Field: "WhsCode", Message: "Warehouse code cannot be empty", Row: d.Row})
			rowHasError = true
		}
		if d.OwnerCode == "" {
			validationErrors = append(validationErrors, ValidationError{Field: "OwnerCode", Message: "Owner code cannot be empty", Row: d.Row})
			rowHasError = true
		}
		if rowHasError {
			continue
		}
		if len(d.LocationCode) != 8 {
			validationErrors = append(validationErrors, ValidationError{Field: "LocationCode", Message: fmt.Sprintf("Location code must be exactly 8 characters; received %d (%s)", len(d.LocationCode), d.LocationCode), Row: d.Row})
			continue
		}
		valid := true
		for _, ch := range d.LocationCode {
			if !((ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9')) {
				valid = false
				break
			}
		}
		if !valid {
			validationErrors = append(validationErrors, ValidationError{Field: "LocationCode", Message: "Location code must contain only uppercase letters and numbers", Row: d.Row})
			continue
		}
		if _, err := strconv.Atoi(d.LocationCode[2:4]); err != nil {
			validationErrors = append(validationErrors, ValidationError{Field: "LocationCode", Message: "Bay (characters 3-4) must be numeric", Row: d.Row})
			continue
		}
		if _, err := strconv.Atoi(d.LocationCode[6:8]); err != nil {
			validationErrors = append(validationErrors, ValidationError{Field: "LocationCode", Message: "Bin (characters 7-8) must be numeric", Row: d.Row})
			continue
		}
		if activeIdx >= 0 {
			v, err := parseExcelBool(getCellx(r, activeIdx))
			if err != nil {
				validationErrors = append(validationErrors, ValidationError{Field: "IsActive", Message: err.Error(), Row: d.Row})
				continue
			}
			d.IsActive = v
		}
		if pickableIdx >= 0 {
			v, err := parseExcelBool(getCellx(r, pickableIdx))
			if err != nil {
				validationErrors = append(validationErrors, ValidationError{Field: "IsPickable", Message: err.Error(), Row: d.Row})
				continue
			}
			d.IsPickable = v
		}
		details = append(details, d)
	}
	return details, validationErrors
}

func parseExcelBool(value string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "true", "1", "yes", "y", "active", "enabled":
		return true, nil
	case "false", "0", "no", "n", "inactive", "disabled":
		return false, nil
	default:
		return false, fmt.Errorf("value must be TRUE/FALSE, YES/NO, or 1/0; received %q", value)
	}
}

func (lc *LocationController) checkDuplicateLocations(details []ExcelLocationDetail) []ValidationError {
	seen := make(map[string]int)
	var errs []ValidationError
	for _, d := range details {
		if first, ok := seen[d.LocationCode]; ok {
			errs = append(errs, ValidationError{Field: "LocationCode", Message: fmt.Sprintf("Duplicate location code (also found on row %d): %s", first, d.LocationCode), Row: d.Row})
		} else {
			seen[d.LocationCode] = d.Row
		}
	}
	return errs
}

func (lc *LocationController) validateWarehouses(tx *gorm.DB, details []ExcelLocationDetail) []ValidationError {
	rowsByCode := map[string][]int{}
	for _, d := range details {
		rowsByCode[d.WhsCode] = append(rowsByCode[d.WhsCode], d.Row)
	}
	var errs []ValidationError
	for code, rowNums := range rowsByCode {
		var wh models.Warehouse
		if err := tx.Where("code = ?", code).First(&wh).Error; err != nil {
			message := fmt.Sprintf("Warehouse not found: %s", code)
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				message = "Failed to validate warehouse: " + err.Error()
			}
			for _, n := range rowNums {
				errs = append(errs, ValidationError{Field: "WhsCode", Message: message, Row: n})
			}
		}
	}
	return errs
}

func (lc *LocationController) validateOwners(tx *gorm.DB, details []ExcelLocationDetail) []ValidationError {
	rowsByCode := map[string][]int{}
	for _, d := range details {
		rowsByCode[d.OwnerCode] = append(rowsByCode[d.OwnerCode], d.Row)
	}
	var errs []ValidationError
	for code, rowNums := range rowsByCode {
		var owner models.Owner
		if err := tx.Where("code = ?", code).First(&owner).Error; err != nil {
			message := fmt.Sprintf("Owner not found: %s", code)
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				message = "Failed to validate owner: " + err.Error()
			}
			for _, n := range rowNums {
				errs = append(errs, ValidationError{Field: "OwnerCode", Message: message, Row: n})
			}
		}
	}
	return errs
}

func getCellx(row []string, index int) string {
	if index >= 0 && index < len(row) {
		return strings.TrimSpace(row[index])
	}
	return ""
}

// GetDistinctRows mengembalikan daftar Row unik dari master Location,
// dipakai untuk populate pilihan checkbox di modal "Print by Row".
func (c *LocationController) GetDistinctRows(ctx *fiber.Ctx) error {
	var rows []string

	if err := c.DB.Model(&models.Location{}).
		Where("is_active = ? AND row IS NOT NULL AND row != ''", true).
		Distinct("row").
		Order("row ASC").
		Pluck("row", &rows).Error; err != nil {
		return ctx.Status(500).JSON(fiber.Map{
			"success": false,
			"message": "Failed to fetch rows",
		})
	}

	return ctx.JSON(fiber.Map{
		"success": true,
		"data":    rows,
	})
}
