package controllers

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"fiber-app/models"

	"github.com/gofiber/fiber/v2"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

type MasterCartonImportError struct {
	Row     int    `json:"row"`
	Message string `json:"message"`
}

type MasterCartonImportResponse struct {
	Success int                       `json:"success"`
	Skipped int                       `json:"skipped"`
	Failed  int                       `json:"failed"`
	Errors  []MasterCartonImportError `json:"errors"`
}

// Download template Excel.
func (c *MasterCartonController) DownloadTemplate(ctx *fiber.Ctx) error {
	f := excelize.NewFile()
	defer func() {
		_ = f.Close()
	}()

	sheet := "Master Carton"

	index, err := f.NewSheet(sheet)
	if err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"success": false,
			"message": "Failed to create Excel sheet",
			"error":   err.Error(),
		})
	}

	f.DeleteSheet("Sheet1")
	f.SetActiveSheet(index)

	headers := []interface{}{
		"Carton Code",
		"Length",
		"Width",
		"Height",
	}

	if err := f.SetSheetRow(sheet, "A1", &headers); err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"success": false,
			"message": "Failed to create Excel header",
			"error":   err.Error(),
		})
	}

	// Format header.
	headerStyle, err := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{
			Bold:  true,
			Color: "FFFFFF",
		},
		Fill: excelize.Fill{
			Type:    "pattern",
			Color:   []string{"4472C4"},
			Pattern: 1,
		},
		Alignment: &excelize.Alignment{
			Horizontal: "center",
			Vertical:   "center",
		},
	})
	if err == nil {
		_ = f.SetCellStyle(sheet, "A1", "D1", headerStyle)
	}

	_ = f.SetColWidth(sheet, "A", "A", 22)
	_ = f.SetColWidth(sheet, "B", "D", 15)
	_ = f.SetRowHeight(sheet, 1, 24)

	// Petunjuk penggunaan template.
	instructionSheet := "Instructions"
	_, err = f.NewSheet(instructionSheet)
	if err == nil {
		instructions := [][]interface{}{
			{"MASTER CARTON IMPORT TEMPLATE"},
			{"1. Isi Carton Code, Length, Width, dan Height."},
			{"2. Length, Width, dan Height boleh diisi 0."},
			{"3. Carton Code tidak boleh kosong."},
			{"4. Volume akan dihitung otomatis oleh sistem."},
			{"5. Kombinasi Carton Code, Length, Width, dan Height harus unik."},
			{"6. Jangan mengubah nama kolom pada sheet Master Carton."},
		}

		for i, row := range instructions {
			cell, _ := excelize.CoordinatesToCellName(1, i+1)
			_ = f.SetSheetRow(instructionSheet, cell, &row)
		}

		_ = f.SetColWidth(instructionSheet, "A", "A", 85)
	}

	buffer, err := f.WriteToBuffer()
	if err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"success": false,
			"message": "Failed to generate Excel template",
			"error":   err.Error(),
		})
	}

	ctx.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	ctx.Set("Content-Disposition", `attachment; filename="master-carton-template.xlsx"`)

	return ctx.Send(buffer.Bytes())
}

// Normalisasi header Excel.
func normalizeMasterCartonHeader(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.ReplaceAll(value, " ", "")
	value = strings.ReplaceAll(value, "_", "")
	value = strings.ReplaceAll(value, "-", "")
	return value
}

// Parse angka dari Excel.
// Nilai 0 diperbolehkan.
func parseMasterCartonNumber(value string) (float64, error) {
	value = strings.TrimSpace(value)

	if value == "" {
		return 0, fmt.Errorf("value cannot be empty")
	}

	value = strings.ReplaceAll(value, ",", ".")

	number, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid number: %s", value)
	}

	if math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, fmt.Errorf("number must be finite")
	}

	if number < 0 {
		return 0, fmt.Errorf("value cannot be negative")
	}

	return number, nil
}

func masterCartonDuplicateKey(code string, length, width, height float64) string {
	return strings.ToLower(strings.TrimSpace(code)) + "|" +
		strconv.FormatFloat(length, 'f', -1, 64) + "|" +
		strconv.FormatFloat(width, 'f', -1, 64) + "|" +
		strconv.FormatFloat(height, 'f', -1, 64)
}

func getMasterCartonUserID(ctx *fiber.Ctx) *uint {
	raw := ctx.Locals("userID")
	if raw == nil {
		return nil
	}

	var id uint

	switch value := raw.(type) {
	case float64:
		if value >= 0 {
			id = uint(value)
		}
	case int:
		if value >= 0 {
			id = uint(value)
		}
	case uint:
		id = value
	case uint64:
		id = uint(value)
	case string:
		parsed, err := strconv.ParseUint(value, 10, 64)
		if err != nil {
			return nil
		}
		id = uint(parsed)
	default:
		return nil
	}

	return &id
}

// Upload Master Carton dari Excel.
func (c *MasterCartonController) UploadExcel(ctx *fiber.Ctx) error {
	file, err := ctx.FormFile("file")
	if err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "Excel file is required. Use multipart field name 'file'.",
		})
	}

	// Maksimal file 10 MB.
	if file.Size > 10*1024*1024 {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "Maximum Excel file size is 10 MB",
		})
	}

	extension := strings.ToLower(file.Filename)
	if !strings.HasSuffix(extension, ".xlsx") {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "Only .xlsx files are supported",
		})
	}

	openedFile, err := file.Open()
	if err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "Failed to open uploaded file",
		})
	}
	defer openedFile.Close()

	excel, err := excelize.OpenReader(openedFile)
	if err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "Invalid Excel file",
			"error":   err.Error(),
		})
	}
	defer func() {
		_ = excel.Close()
	}()

	sheets := excel.GetSheetList()
	if len(sheets) == 0 {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "Excel worksheet not found",
		})
	}

	rows, err := excel.GetRows(sheets[0])
	if err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "Failed to read Excel rows",
			"error":   err.Error(),
		})
	}

	if len(rows) < 2 {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "Excel file does not contain any data",
		})
	}

	// Mapping kolom berdasarkan header.
	headerMap := make(map[string]int)

	for index, header := range rows[0] {
		headerMap[normalizeMasterCartonHeader(header)] = index
	}

	requiredHeaders := []string{
		"cartoncode",
		"length",
		"width",
		"height",
	}

	for _, header := range requiredHeaders {
		if _, exists := headerMap[header]; !exists {
			return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"success": false,
				"message": fmt.Sprintf("Required column '%s' is missing", header),
			})
		}
	}

	getValue := func(row []string, column string) string {
		index := headerMap[column]
		if index >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[index])
	}

	result := MasterCartonImportResponse{
		Errors: make([]MasterCartonImportError, 0),
	}

	tx := c.DB.Begin()
	if tx.Error != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"success": false,
			"message": "Failed to start database transaction",
			"error":   tx.Error.Error(),
		})
	}

	rollback := func() {
		_ = tx.Rollback().Error
	}

	userID := getMasterCartonUserID(ctx)

	// Mencegah duplikat antarbaris dalam file yang sama.
	seen := make(map[string]struct{})

	for rowIndex := 1; rowIndex < len(rows); rowIndex++ {
		row := rows[rowIndex]
		excelRowNumber := rowIndex + 1

		cartonCode := getValue(row, "cartoncode")
		lengthValue := getValue(row, "length")
		widthValue := getValue(row, "width")
		heightValue := getValue(row, "height")

		// Lewati baris yang benar-benar kosong.
		if cartonCode == "" &&
			lengthValue == "" &&
			widthValue == "" &&
			heightValue == "" {
			continue
		}

		if cartonCode == "" {
			result.Failed++
			result.Errors = append(result.Errors, MasterCartonImportError{
				Row:     excelRowNumber,
				Message: "Carton Code cannot be empty",
			})
			continue
		}

		length, errLength := parseMasterCartonNumber(lengthValue)
		width, errWidth := parseMasterCartonNumber(widthValue)
		height, errHeight := parseMasterCartonNumber(heightValue)

		if errLength != nil || errWidth != nil || errHeight != nil {
			message := "Invalid dimension value"

			if errLength != nil {
				message = "Length: " + errLength.Error()
			} else if errWidth != nil {
				message = "Width: " + errWidth.Error()
			} else if errHeight != nil {
				message = "Height: " + errHeight.Error()
			}

			result.Failed++
			result.Errors = append(result.Errors, MasterCartonImportError{
				Row:     excelRowNumber,
				Message: message,
			})
			continue
		}

		duplicateKey := masterCartonDuplicateKey(
			cartonCode,
			length,
			width,
			height,
		)

		if _, exists := seen[duplicateKey]; exists {
			result.Skipped++
			result.Errors = append(result.Errors, MasterCartonImportError{
				Row:     excelRowNumber,
				Message: "Duplicate combination found in uploaded Excel",
			})
			continue
		}

		seen[duplicateKey] = struct{}{}

		// Cek kombinasi yang sudah ada di database.
		var existing models.MasterCarton

		err := tx.Where(
			"length = ? AND width = ? AND height = ? AND carton_code = ?",
			length,
			width,
			height,
			cartonCode,
		).First(&existing).Error

		if err == nil {
			result.Skipped++
			result.Errors = append(result.Errors, MasterCartonImportError{
				Row:     excelRowNumber,
				Message: "Master Carton already exists in database",
			})
			continue
		}

		if err != nil && err != gorm.ErrRecordNotFound {
			rollback()
			return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"success": false,
				"message": "Failed to check existing Master Carton",
				"error":   err.Error(),
			})
		}

		carton := models.MasterCarton{
			CartonCode: cartonCode,
			Length:     length,
			Width:      width,
			Height:     height,
			Volume:     length * width * height,
			CreatedBy:  userID,
		}

		if err := tx.Create(&carton).Error; err != nil {
			rollback()
			return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"success": false,
				"message": fmt.Sprintf("Failed to insert Master Carton at Excel row %d", excelRowNumber),
				"error":   err.Error(),
			})
		}

		result.Success++
	}

	if err := tx.Commit().Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"success": false,
			"message": "Failed to commit Master Carton import",
			"error":   err.Error(),
		})
	}

	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true,
		"message": "Master Carton Excel import completed",
		"data":    result,
	})
}
