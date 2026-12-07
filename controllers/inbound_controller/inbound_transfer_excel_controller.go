package inbound_controller

import (
	"errors"
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"
	"time"

	"fiber-app/controllers/helpers"
	"fiber-app/models"
	"fiber-app/repositories"

	"github.com/gofiber/fiber/v2"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

const transferInboundSheetName = "Item Transfer Detail"

var transferInboundRequiredHeaders = []string{
	"transfer no",
	"date",
	"original warehouse",
	"transfer to warehouse",
	"item code",
	"part code item",
	"item name",
	"model name item",
	"quantity",
	"unit",
	"serial number/production",
	"process item transfer",
}

type transferInboundRow struct {
	Row               int
	TransferNo        string
	InboundDate       string
	OriginalWarehouse string
	TargetWarehouse   string
	ItemCode          string
	PartCode          string
	ItemName          string
	ModelName         string
	Quantity          float64
	Unit              string
	SerialNumber      string
	Process           string
}

type transferInboundHeaderMap map[string]int

// CreateInboundFromTransferExcelFile imports an inventory transfer-out Excel
// file as an inbound receipt. It intentionally uses a separate endpoint and
// parser; the production Furuno endpoint is not changed.
func (c *InboundController) CreateInboundFromTransferExcelFile(ctx *fiber.Ctx) error {
	ownerCode := strings.TrimSpace(ctx.FormValue("owner_code"))
	if ownerCode == "" {
		return transferUploadError(ctx, fiber.StatusBadRequest, "Owner code is required", nil)
	}

	// handlingIDRaw := strings.TrimSpace(ctx.FormValue("handling_id"))
	// handlingID, err := strconv.Atoi(handlingIDRaw)
	// if err != nil || handlingID < 0 {
	// 	return transferUploadError(ctx, fiber.StatusBadRequest, "Invalid handling_id", nil)
	// }

	userID, ok := transferCurrentUserID(ctx.Locals("userID"))
	if !ok {
		return transferUploadError(ctx, fiber.StatusUnauthorized, "Invalid user ID", nil)
	}

	file, err := ctx.FormFile("file")
	if err != nil {
		return transferUploadError(ctx, fiber.StatusBadRequest, "No file uploaded or invalid file", []FurunoInboundExcelRowError{{
			Row: 0, Message: "File Error", Detail: err.Error(),
		}})
	}
	if !strings.HasSuffix(strings.ToLower(file.Filename), ".xlsx") {
		return transferUploadError(ctx, fiber.StatusBadRequest, "Invalid file format. Only .xlsx files are allowed", nil)
	}
	if file.Size > 10*1024*1024 {
		return transferUploadError(ctx, fiber.StatusBadRequest, "File size exceeds maximum limit of 10MB", nil)
	}

	stream, err := file.Open()
	if err != nil {
		return transferUploadError(ctx, fiber.StatusBadRequest, "Failed to open uploaded file", []FurunoInboundExcelRowError{{
			Row: 0, Message: "File Error", Detail: err.Error(),
		}})
	}
	defer stream.Close()

	book, err := excelize.OpenReader(stream)
	if err != nil {
		return transferUploadError(ctx, fiber.StatusBadRequest, "Failed to read Excel file", []FurunoInboundExcelRowError{{
			Row: 0, Message: "Excel Read Error", Detail: err.Error(),
		}})
	}
	defer book.Close()

	sheet, err := findFurunoInboundSheet(book, transferInboundSheetName)
	if err != nil {
		return transferUploadError(ctx, fiber.StatusBadRequest,
			fmt.Sprintf("Sheet '%s' not found. Available sheets: %s", transferInboundSheetName, strings.Join(book.GetSheetList(), ", ")), nil)
	}

	rows, err := book.GetRows(sheet)
	if err != nil {
		return transferUploadError(ctx, fiber.StatusBadRequest, "Failed to read rows from Excel", []FurunoInboundExcelRowError{{
			Row: 0, Message: "Sheet Read Error", Detail: err.Error(),
		}})
	}
	if len(rows) < 2 {
		return transferUploadError(ctx, fiber.StatusBadRequest, "Excel file contains no data rows", nil)
	}

	headerMap, err := buildTransferInboundHeaderMap(rows[0])
	if err != nil {
		return transferUploadError(ctx, fiber.StatusBadRequest, err.Error(), nil)
	}

	parsedRows, validationErrors := parseTransferInboundRows(rows, headerMap)
	if len(validationErrors) > 0 {
		return ctx.Status(fiber.StatusBadRequest).JSON(FurunoInboundUploadResponse{
			Success: false, Message: fmt.Sprintf("Validation failed with %d error(s)", len(validationErrors)),
			TotalRows: len(rows) - 1, ProcessedRows: len(parsedRows), ValidationErrors: validationErrors,
		})
	}
	if len(parsedRows) == 0 {
		return transferUploadError(ctx, fiber.StatusBadRequest, "No valid transfer rows found", nil)
	}

	// One Transfer No must describe exactly one source warehouse, target
	// warehouse and date. The grouping key is the Transfer No itself.
	grouped := make(map[string][]transferInboundRow)
	transferNos := make([]string, 0)
	for _, row := range parsedRows {
		if _, exists := grouped[row.TransferNo]; !exists {
			transferNos = append(transferNos, row.TransferNo)
		}
		grouped[row.TransferNo] = append(grouped[row.TransferNo], row)
	}
	for transferNo, items := range grouped {
		first := items[0]
		for _, item := range items[1:] {
			if !strings.EqualFold(item.OriginalWarehouse, first.OriginalWarehouse) ||
				!strings.EqualFold(item.TargetWarehouse, first.TargetWarehouse) ||
				item.InboundDate != first.InboundDate {
				return transferUploadError(ctx, fiber.StatusBadRequest,
					fmt.Sprintf("Transfer No '%s' has inconsistent Original Warehouse, Transfer To Warehouse, or Date", transferNo),
					[]FurunoInboundExcelRowError{{Row: item.Row, Message: "Transfer Header Mismatch"}})
			}
		}
	}

	tx := c.DB.Begin()
	if tx.Error != nil {
		return transferUploadError(ctx, fiber.StatusInternalServerError, "Failed to start database transaction", []FurunoInboundExcelRowError{{
			Row: 0, Message: "Transaction Error", Detail: tx.Error.Error(),
		}})
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			_ = tx.Rollback().Error
			log.Printf("Panic recovered in CreateInboundFromTransferExcelFile: %v", recovered)
		}
	}()

	var policy models.InventoryPolicy
	if err := tx.Where("owner_code = ?", ownerCode).First(&policy).Error; err != nil {
		_ = tx.Rollback().Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return transferUploadError(ctx, fiber.StatusNotFound, "Owner not found: "+ownerCode, nil)
		}
		return transferUploadError(ctx, fiber.StatusInternalServerError, "Failed to validate owner", []FurunoInboundExcelRowError{{
			Row: 0, Message: "Owner Validation Error", Detail: err.Error(),
		}})
	}

	// Duplicate transfer numbers are skipped, matching the existing Furuno
	// import's receipt-level duplicate handling.
	validTransferNos := make([]string, 0, len(transferNos))
	skipped := make([]FurunoInboundSkippedReceipt, 0)
	for _, transferNo := range transferNos {
		var count int64
		if err := tx.Model(&models.InboundHeader{}).Where("receipt_id = ?", transferNo).Count(&count).Error; err != nil {
			_ = tx.Rollback().Error
			return transferUploadError(ctx, fiber.StatusInternalServerError, "Failed to check duplicate transfer number", []FurunoInboundExcelRowError{{
				Row: 0, Message: "Duplicate Check Error", Detail: err.Error(),
			}})
		}
		if count > 0 {
			skipped = append(skipped, FurunoInboundSkippedReceipt{
				ReceiptID: transferNo, Reason: fmt.Sprintf("Receipt ID '%s' already exists", transferNo),
			})
		} else {
			validTransferNos = append(validTransferNos, transferNo)
		}
	}
	if len(validTransferNos) == 0 {
		_ = tx.Rollback().Error
		return ctx.Status(fiber.StatusOK).JSON(FurunoInboundUploadResponse{
			Success: false, Message: "No valid inbound to process. All transfer numbers already exist.",
			TotalRows: len(rows) - 1, ProcessedRows: len(parsedRows), FailedCount: len(skipped),
			SkippedReceipts: skipped, InboundNumbers: []string{},
		})
	}

	repo := repositories.NewInboundRepository(tx)
	inboundNumbers := make([]string, 0, len(validTransferNos))
	successItems := 0

	for _, transferNo := range validTransferNos {
		items := grouped[transferNo]
		first := items[0]

		// Original Warehouse is the supplier name in the supplier master.
		var supplier models.Supplier
		err := tx.Where(
			"LOWER(LTRIM(RTRIM(supplier_name))) = LOWER(LTRIM(RTRIM(?)))", first.OriginalWarehouse,
		).Where("owner_code = ?", ownerCode).Where("is_active = ?", true).First(&supplier).Error
		if err != nil {
			_ = tx.Rollback().Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return transferUploadError(ctx, fiber.StatusBadRequest,
					fmt.Sprintf("Supplier not found or inactive for Original Warehouse: %s", first.OriginalWarehouse),
					[]FurunoInboundExcelRowError{{Row: first.Row, Message: "Supplier Not Found",
						Detail: fmt.Sprintf("Original Warehouse '%s' must match an active supplier_name under owner '%s'", first.OriginalWarehouse, ownerCode)}})
			}
			return transferUploadError(ctx, fiber.StatusInternalServerError, "Failed to validate supplier", []FurunoInboundExcelRowError{{
				Row: first.Row, Message: "Supplier Validation Error", Detail: err.Error(),
			}})
		}

		// Resolve Transfer To Warehouse by exact code first, then exact name.
		first.TargetWarehouse = "WH-B"
		var warehouse models.Warehouse
		err = tx.Where("code = ?", first.TargetWarehouse).First(&warehouse).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = tx.Where("LOWER(LTRIM(RTRIM(name))) = LOWER(LTRIM(RTRIM(?)))", first.TargetWarehouse).First(&warehouse).Error
		}
		if err != nil {
			_ = tx.Rollback().Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return transferUploadError(ctx, fiber.StatusBadRequest,
					fmt.Sprintf("Target warehouse not found: %s", first.TargetWarehouse),
					[]FurunoInboundExcelRowError{{Row: first.Row, Message: "Warehouse Not Found",
						Detail: "Transfer To Warehouse must match an existing warehouse code or name"}})
			}
			return transferUploadError(ctx, fiber.StatusInternalServerError, "Failed to validate target warehouse", []FurunoInboundExcelRowError{{
				Row: first.Row, Message: "Warehouse Validation Error", Detail: err.Error(),
			}})
		}

		inboundNo, err := repo.GenerateInboundNo()
		if err != nil {
			_ = tx.Rollback().Error
			return transferUploadError(ctx, fiber.StatusInternalServerError, "Failed to generate inbound number", []FurunoInboundExcelRowError{{
				Row: first.Row, Message: "Generation Error", Detail: err.Error(),
			}})
		}

		now := time.Now()
		header := models.InboundHeader{
			InboundNo: inboundNo, OwnerCode: ownerCode, WhsCode: warehouse.Code,
			ReceiptID: transferNo, SupplierId: int(supplier.ID), Supplier: supplier.SupplierCode,
			Status: "open", RawStatus: "DRAFT", DraftTime: now,
			InboundDate: first.InboundDate, Type: "NORMAL",
			Remarks: fmt.Sprintf("TRANSFER | Transfer No: %s | From: %s | To: %s",
				transferNo, first.OriginalWarehouse, first.TargetWarehouse),
			Integration: false, ArrivalTime: now.Format("15:04"),
			CreatedBy: userID, UpdatedBy: userID,
		}
		if err := tx.Create(&header).Error; err != nil {
			_ = tx.Rollback().Error
			return transferUploadError(ctx, fiber.StatusInternalServerError, "Failed to create inbound header", []FurunoInboundExcelRowError{{
				Row: first.Row, Message: "Header Insert Error", Detail: err.Error(),
			}})
		}

		ref := models.InboundReference{InboundId: uint(header.ID), RefNo: transferNo}
		if err := tx.Create(&ref).Error; err != nil {
			_ = tx.Rollback().Error
			return transferUploadError(ctx, fiber.StatusInternalServerError, "Failed to create inbound reference", []FurunoInboundExcelRowError{{
				Row: first.Row, Message: "Reference Insert Error", Detail: err.Error(),
			}})
		}

		// Reuse the same bundle expansion logic used by Furuno.
		furunoRows := make([]FurunoInboundRow, 0, len(items))
		for _, item := range items {
			furunoRows = append(furunoRows, FurunoInboundRow{
				Row: item.Row, ReceiptID: item.TransferNo, InboundDate: item.InboundDate,
				ItemCode: item.ItemCode, PartCode: item.PartCode, ItemName: item.ItemName,
				ModelName: item.ModelName, Quantity: item.Quantity, Unit: item.Unit,
				Supplier: item.OriginalWarehouse, SerialNumber: item.SerialNumber,
			})
		}
		expanded, err := c.expandFurunoInboundItems(tx, furunoRows)
		if err != nil {
			_ = tx.Rollback().Error
			return transferUploadError(ctx, fiber.StatusBadRequest, "Failed to expand transfer items", []FurunoInboundExcelRowError{{
				Row: first.Row, Message: "Bundle Expansion Error", Detail: err.Error(),
			}})
		}
		if len(expanded) == 0 {
			_ = tx.Rollback().Error
			return transferUploadError(ctx, fiber.StatusBadRequest, "No items after bundle expansion", nil)
		}

		seenSerials := make(map[string]struct{})

		for _, item := range expanded {

			serials := splitFurunoInboundSerials(item.SerialNumber)

			// Filter serial duplikat.
			uniqueSerials := make([]string, 0, len(serials))

			for _, serial := range serials {
				serial = strings.TrimSpace(serial)

				if serial == "" {
					continue
				}

				serialKey := strings.ToUpper(serial)

				if _, exists := seenSerials[serialKey]; exists {
					continue
				}

				seenSerials[serialKey] = struct{}{}
				uniqueSerials = append(uniqueSerials, serial)
			}

			// Hanya serial unik yang digunakan selanjutnya.
			// serialValue := strings.Join(uniqueSerials, ",")

			var product models.Product
			if err := tx.Where("item_code = ?", strings.TrimSpace(item.ItemCode)).First(&product).Error; err != nil {
				_ = tx.Rollback().Error
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return transferUploadError(ctx, fiber.StatusNotFound, "Product not found: "+item.ItemCode, []FurunoInboundExcelRowError{{
						Row: item.Row, Message: "Product Not Found", Detail: "SKU: " + item.ItemCode,
					}})
				}
				return transferUploadError(ctx, fiber.StatusInternalServerError, "Failed to lookup product", []FurunoInboundExcelRowError{{
					Row: item.Row, Message: "Product Lookup Error", Detail: err.Error(),
				}})
			}

			var uom models.UomConversion
			if err := tx.Where("item_code = ? AND factor = 1", product.ItemCode).First(&uom).Error; err != nil {
				if err2 := tx.Where("item_code = ?", product.ItemCode).First(&uom).Error; err2 != nil {
					_ = tx.Rollback().Error
					return transferUploadError(ctx, fiber.StatusNotFound, "UOM conversion not found for SKU: "+item.ItemCode, []FurunoInboundExcelRowError{{
						Row: item.Row, Message: "UOM Not Found", Detail: "SKU: " + item.ItemCode,
					}})
				}
			}
			detailUOM := uom.FromUom
			if strings.TrimSpace(item.Unit) != "" {
				var excelUOM models.UomConversion
				if err := tx.Where("item_code = ? AND from_uom = ?", product.ItemCode, strings.TrimSpace(item.Unit)).First(&excelUOM).Error; err == nil {
					uom = excelUOM
					detailUOM = excelUOM.FromUom
				}
			}

			// serials := splitFurunoInboundSerials(item.SerialNumber)
			// isSerial := product.HasSerial
			// serialValue := ""
			// if len(serials) > 0 {
			// 	isSerial = "Y"
			// }
			detail := models.InboundDetail{
				OwnerCode: ownerCode, WhsCode: warehouse.Code, DivisionCode: "REGULAR",
				InboundId: int(header.ID), InboundNo: inboundNo, ItemId: product.ID,
				ProductNumber: product.ProductNumber, ItemCode: product.ItemCode,
				Barcode: uom.Ean, Quantity: item.Quantity, RcvLocation: "",
				QaStatus: "A", Location: "", Status: "draft", RecDate: item.InboundDate,
				Uom: detailUOM, RefId: int(ref.ID), RefNo: ref.RefNo,
				// IsSerial: isSerial,
				// SerialNumber: serialValue,
				HandlingUsed: "", Remarks: item.PartCode,
				BundleProductID: item.BundleProductID, BundleProductCode: item.BundleProductCode,
				BundleQuantity: item.BundleQuantity, CreatedBy: userID, UpdatedBy: userID,
			}
			if err := tx.Create(&detail).Error; err != nil {
				_ = tx.Rollback().Error
				return transferUploadError(ctx, fiber.StatusInternalServerError, "Failed to create inbound detail for SKU: "+item.ItemCode, []FurunoInboundExcelRowError{{
					Row: item.Row, Message: "Detail Insert Error", Detail: err.Error(),
				}})
			}

			for _, serial := range uniqueSerials {
				record := models.InboundSerial{
					InboundId:       int(header.ID),
					InboundDetailId: int(detail.ID),
					SerialNumber:    serial,
					CreatedBy:       userID,
					UpdatedBy:       userID,
				}

				if err := tx.Create(&record).Error; err != nil {
					_ = tx.Rollback().Error

					return transferUploadError(
						ctx,
						fiber.StatusInternalServerError,
						"Failed to insert inbound serial",
						[]FurunoInboundExcelRowError{{
							Row:     item.Row,
							Message: "Serial Insert Error",
							Detail:  err.Error(),
						}},
					)
				}
			}
			successItems++
		}

		if err := helpers.InsertTransactionHistory(tx, inboundNo, "open", "INBOUND",
			fmt.Sprintf("Created from Transfer Excel - Transfer No: %s", transferNo), userID); err != nil {
			// Match Furuno behavior: history failure is logged, not fatal.
			log.Printf("Warning: Failed to insert transaction history for %s: %v", inboundNo, err)
		}
		inboundNumbers = append(inboundNumbers, inboundNo)
	}

	if err := tx.Commit().Error; err != nil {
		return transferUploadError(ctx, fiber.StatusInternalServerError, "Failed to commit transaction", []FurunoInboundExcelRowError{{
			Row: 0, Message: "Transaction Commit Error", Detail: err.Error(),
		}})
	}

	message := fmt.Sprintf("Created %d inbound(s) with %d item(s) from Transfer Excel", len(inboundNumbers), successItems)
	if len(skipped) > 0 {
		message += fmt.Sprintf(". %d transfer(s) skipped because already exist", len(skipped))
	}
	return ctx.Status(fiber.StatusOK).JSON(FurunoInboundUploadResponse{
		Success: true, Message: message, TotalRows: len(rows) - 1,
		ProcessedRows: len(parsedRows), SuccessCount: successItems,
		FailedCount: len(skipped), InboundNumbers: inboundNumbers, SkippedReceipts: skipped,
	})
}

func transferUploadError(ctx *fiber.Ctx, status int, message string, details []FurunoInboundExcelRowError) error {
	return ctx.Status(status).JSON(FurunoInboundUploadResponse{
		Success: false, Message: message, Errors: details,
	})
}

func transferCurrentUserID(value interface{}) (int, bool) {
	switch v := value.(type) {
	case float64:
		id := int(v)
		return id, id > 0 && float64(id) == v
	case int:
		return v, v > 0
	case uint:
		id := int(v)
		return id, id > 0
	case string:
		id, err := strconv.Atoi(strings.TrimSpace(v))
		return id, err == nil && id > 0
	default:
		return 0, false
	}
}

func buildTransferInboundHeaderMap(headers []string) (transferInboundHeaderMap, error) {
	result := make(transferInboundHeaderMap)
	for index, header := range headers {
		key := normalizeFurunoInboundHeader(header)
		if key == "" {
			continue
		}
		if _, duplicate := result[key]; duplicate {
			return nil, fmt.Errorf("duplicate Excel header found: '%s'", header)
		}
		result[key] = index
	}
	for _, required := range transferInboundRequiredHeaders {
		if _, ok := result[required]; !ok {
			return nil, fmt.Errorf("required Excel header '%s' not found", required)
		}
	}
	return result, nil
}

func parseTransferInboundRows(rows [][]string, headerMap transferInboundHeaderMap) ([]transferInboundRow, []FurunoInboundValidationError) {
	result := make([]transferInboundRow, 0)
	validation := make([]FurunoInboundValidationError, 0)

	for i := 1; i < len(rows); i++ {
		row := rows[i]
		rowNumber := i + 1
		if furunoInboundRowIsEmpty(row) {
			continue
		}
		cell := func(name string) string {
			index, ok := headerMap[normalizeFurunoInboundHeader(name)]
			if !ok || index < 0 || index >= len(row) {
				return ""
			}
			return strings.TrimSpace(row[index])
		}
		addError := func(field, message string) {
			validation = append(validation, FurunoInboundValidationError{Row: rowNumber, Field: field, Message: message})
		}

		transferNo := cell("Transfer No")
		dateRaw := cell("Date")
		source := cell("Original Warehouse")
		target := cell("Transfer To Warehouse")
		itemCodeRaw := cell("Item Code")
		qtyRaw := cell("Quantity")
		process := cell("Process Item Transfer")

		rowInvalid := false
		if transferNo == "" {
			addError("Transfer No", "Transfer No cannot be empty")
			rowInvalid = true
		}
		if dateRaw == "" {
			addError("Date", "Date cannot be empty")
			rowInvalid = true
		}
		parsedDate := parseTransferInboundDate(dateRaw)
		if dateRaw != "" && parsedDate == "" {
			addError("Date", "Invalid date: "+dateRaw)
			rowInvalid = true
		}
		if source == "" {
			addError("Original Warehouse", "Original Warehouse cannot be empty")
			rowInvalid = true
		}
		if target == "" {
			addError("Transfer To Warehouse", "Transfer To Warehouse cannot be empty")
			rowInvalid = true
		}
		if itemCodeRaw == "" {
			addError("Item Code", "Item Code cannot be empty")
			rowInvalid = true
		}
		qty, qtyErr := strconv.ParseFloat(strings.ReplaceAll(qtyRaw, ",", ""), 64)
		if qtyRaw == "" || qtyErr != nil || math.IsNaN(qty) || math.IsInf(qty, 0) || qty <= 0 {
			addError("Quantity", "Quantity must be a number greater than zero")
			rowInvalid = true
		}
		if !strings.EqualFold(strings.TrimSpace(process), "Transfer Out") {
			addError("Process Item Transfer", "Only rows with Process Item Transfer = 'Transfer Out' can be imported")
			rowInvalid = true
		}
		if rowInvalid {
			continue
		}

		result = append(result, transferInboundRow{
			Row: rowNumber, TransferNo: transferNo, InboundDate: parsedDate,
			OriginalWarehouse: source, TargetWarehouse: target,
			ItemCode: cleanFurunoInboundItemCode(itemCodeRaw),
			PartCode: cell("Part Code Item"), ItemName: cell("Item Name"),
			ModelName: cell("Model Name Item"), Quantity: qty, Unit: cell("Unit"),
			SerialNumber: cell("Serial Number/Production"), Process: process,
		})
	}
	return result, validation
}

func parseTransferInboundDate(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	// Excel serial date; truncate fractional day because inbound date is date-only.
	if serial, err := strconv.ParseFloat(raw, 64); err == nil && serial > 0 && serial < 100000 {
		days := int(math.Floor(serial))
		return time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, days).Format("2006-01-02")
	}
	layouts := []string{
		"2006-01-02", "2006-01-02 15:04:05", "2006-01-02 15:04",
		"02/01/2006", "02/01/2006 15:04:05", "02/01/2006 15:04",
		"01/02/2006", "1/2/2006", "2/1/2006",
		"02-01-2006", "02-01-06", "2-Jan-06", "02-Jan-06",
		"2-January-06", "02-January-06", "2-Jan-2006", "02-Jan-2006",
		"2 January 2006", "02 January 2006", "2 Jan 2006", "02 Jan 2006",
	}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed.Format("2006-01-02")
		}
	}
	return ""
}
