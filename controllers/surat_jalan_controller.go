package controllers

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"fiber-app/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type sjPackageSelection struct {
	OutboundNo    string   `json:"outbound_no"`
	OrderDetailID string   `json:"order_detail_id"`
	PackageIDs    []uint64 `json:"package_ids"`
}
type sjPayload struct {
	SJDate          string               `json:"sj_date"`
	Driver          string               `json:"driver"`
	DriverPhone     string               `json:"driver_phone"`
	TruckType       string               `json:"truck_type"`
	TruckSize       string               `json:"truck_size"`
	TruckNo         string               `json:"truck_no"`
	TransporterCode string               `json:"transporter_code"`
	TransporterName string               `json:"transporter_name"`
	Remarks         string               `json:"remarks"`
	Items           []sjPackageSelection `json:"items"`
}

func sjUserID(c *fiber.Ctx) int {
	v, ok := c.Locals("userID").(float64)
	if !ok {
		return 0
	}
	return int(v)
}
func sjID(v interface{}) string { return fmt.Sprint(v) }

// nextSJNo must be called inside the same SQL Server transaction used to insert the header.
// The unique SJNo index plus UPDLOCK/HOLDLOCK serializes the daily sequence allocation.

// func nextSJNo(tx *gorm.DB, now time.Time) (string, error) {
// 	loc, err := time.LoadLocation("Asia/Jakarta")
// 	if err != nil {
// 		loc = time.FixedZone("WIB", 7*60*60)
// 	}

// 	date := now.In(loc).Format("20060102")
// 	prefix := "YIID-PILOT-" + date + "-"

// 	var last string

// 	err = tx.Raw(`
// 		SELECT TOP 1 sj_no
// 		FROM surat_jalan_headers WITH (UPDLOCK, HOLDLOCK)
// 		WHERE sj_no >= ?
// 		  AND sj_no < ?
// 		ORDER BY sj_no DESC
// 	`, prefix, prefix+"~").Scan(&last).Error

// 	if err != nil {
// 		return "", err
// 	}

// 	next := 1

// 	if last != "" {
// 		lastNumber := strings.TrimPrefix(last, prefix)

// 		n, parseErr := strconv.Atoi(lastNumber)
// 		if parseErr != nil {
// 			return "", fmt.Errorf("invalid SJ number format: %s", last)
// 		}

// 		next = n + 1
// 	}

// 	return fmt.Sprintf("%s%04d", prefix, next), nil
// }

func nextSJNo(tx *gorm.DB, now time.Time) (string, error) {
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		loc = time.FixedZone("WIB", 7*60*60)
	}

	date := now.In(loc).Format("20060102")
	prefix := "YIID-PILOT-" + date + "-"
	resource := "SJ_GENERATOR_" + date

	// 1. Acquire exclusive application lock.
	var lockResult struct {
		LockResult int `gorm:"column:lock_result"`
	}

	err = tx.Raw(`
        DECLARE @result INT;

        EXEC @result = sys.sp_getapplock
            @Resource = ?,
            @LockMode = 'Exclusive',
            @LockOwner = 'Transaction',
            @LockTimeout = 15000;

        SELECT CAST(@result AS INT) AS lock_result;
    `, resource).Scan(&lockResult).Error

	if err != nil {
		return "", fmt.Errorf("acquire SJ lock: %w", err)
	}

	if lockResult.LockResult < 0 {
		return "", fmt.Errorf(
			"SJ lock failed with result: %d",
			lockResult.LockResult,
		)
	}

	// 2. Read the latest SJ number.
	var result struct {
		LastSJ string `gorm:"column:last_sj"`
	}

	err = tx.Raw(`
        SELECT ISNULL(MAX(sj_no), '') AS last_sj
        FROM dbo.surat_jalan_headers
        WHERE sj_no LIKE ?
    `, prefix+"%").Scan(&result).Error

	if err != nil {
		return "", fmt.Errorf("read latest SJ number: %w", err)
	}

	// 3. Calculate next sequence.
	next := 1

	if result.LastSJ != "" {
		lastNumber := strings.TrimPrefix(result.LastSJ, prefix)

		if lastNumber == result.LastSJ {
			return "", fmt.Errorf(
				"invalid SJ prefix: %s",
				result.LastSJ,
			)
		}

		n, err := strconv.Atoi(lastNumber)
		if err != nil {
			return "", fmt.Errorf(
				"invalid SJ sequence: %s",
				result.LastSJ,
			)
		}

		next = n + 1
	}

	// 4. Generate SJ number.
	sjNo := fmt.Sprintf("%s%04d", prefix, next)

	return sjNo, nil
}

func sjError(c *fiber.Ctx, code int, msg string, err error) error {
	out := fiber.Map{"success": false, "message": msg}
	if err != nil {
		out["error"] = err.Error()
	}
	return c.Status(code).JSON(out)
}

// GetSuratJalanListByOrderNo returns all SJ documents belonging to an SPK.
func (h *ShippingController) GetSuratJalanListByOrderNo(c *fiber.Ctx) error {
	orderNo := strings.TrimSpace(c.Params("order_no"))
	var order models.OrderHeader
	if err := h.DB.Where("order_no = ?", orderNo).First(&order).Error; err != nil {
		return sjError(c, 404, "SPK not found", err)
	}
	var rows []models.SuratJalanHeader
	if err := h.DB.Where("order_no = ?", orderNo).Order("id DESC").Find(&rows).Error; err != nil {
		return sjError(c, 500, "Failed to get SJ list", err)
	}
	type sjListRow struct {
		models.SuratJalanHeader
		ShipmentIDs []string `json:"shipment_ids"`
	}
	result := make([]sjListRow, 0, len(rows))
	byID := make(map[uint64]int, len(rows))
	for _, row := range rows {
		byID[row.ID] = len(result)
		result = append(result, sjListRow{SuratJalanHeader: row, ShipmentIDs: []string{}})
	}
	if len(rows) > 0 {
		ids := make([]uint64, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
		var details []models.SuratJalanDetail
		if err := h.DB.Table("surat_jalan_details AS sjd").
			Select("sjd.sj_id, COALESCE(NULLIF(sjd.shipment_id, ''), oh.shipment_id) AS shipment_id").
			Joins("LEFT JOIN outbound_headers AS oh ON oh.id = TRY_CONVERT(bigint, sjd.outbound_id)").
			Where("sjd.sj_id IN ?", ids).Order("shipment_id").Scan(&details).Error; err != nil {
			return sjError(c, 500, "Failed to get delivery note orders", err)
		}
		seen := make(map[uint64]map[string]bool, len(rows))
		for _, detail := range details {
			index, ok := byID[detail.SJID]
			if !ok {
				continue
			}
			if seen[detail.SJID] == nil {
				seen[detail.SJID] = map[string]bool{}
			}
			shipmentID := strings.TrimSpace(detail.ShipmentID)
			if shipmentID != "" && !seen[detail.SJID][shipmentID] {
				result[index].ShipmentIDs = append(result[index].ShipmentIDs, shipmentID)
				seen[detail.SJID][shipmentID] = true
			}
		}
	}
	return c.JSON(fiber.Map{"success": true, "data": result})
}

// GetAvailablePackages lists package rows from outbound_barcodes not reserved by any active SJ.
func (h *ShippingController) GetAvailablePackages(c *fiber.Ctx) error {
	orderNo := strings.TrimSpace(c.Params("order_no"))
	var order models.OrderHeader
	if err := h.DB.
		Where("order_no = ?", orderNo).
		First(&order).Error; err != nil {
		return sjError(c, 404, "SPK not found", err)
	}
	var details []models.OrderDetail
	if err := h.DB.
		Where("order_id = ?", order.ID).
		Find(&details).Error; err != nil {
		return sjError(c, 500, "Failed to get SPK DO list", err)
	}
	outboundNos := make([]string, 0, len(details))
	validDO := map[string]bool{}
	for _, d := range details {
		outboundNos = append(outboundNos, d.OutboundNo)
		validDO[d.OutboundNo] = true
	}
	if len(outboundNos) == 0 {
		return c.JSON(fiber.Map{"success": true, "data": []interface{}{}})
	}
	reserved := h.DB.Table("surat_jalan_packages AS sjp").
		Select("sjp.outbound_barcode_id").
		Where("sjp.is_active = ?", true)
	if sjNo := strings.TrimSpace(c.Query("sj_no")); sjNo != "" {
		reserved = reserved.
			Joins("JOIN surat_jalan_details AS sjd ON sjd.id = sjp.sj_detail_id").
			Joins("JOIN surat_jalan_headers AS sjh ON sjh.id = sjd.sj_id").
			Where("sjh.sj_no <> ?", sjNo)
	}
	var packages []models.OutboundBarcode
	err := h.DB.Debug().
		Preload("Product").
		Preload("OutboundHeader").
		Where("outbound_no IN ?", outboundNos).
		Where("id NOT IN (?)", reserved).
		Order("outbound_no, carton_code, id").Find(&packages).Error
	if err != nil {
		return sjError(c, 500, "Failed to get available packages", err)
	}
	return c.JSON(fiber.Map{"success": true, "data": packages})
}

// CreateSuratJalan creates a draft and reserves all selected physical package records atomically.
func (h *ShippingController) CreateSuratJalan(c *fiber.Ctx) error {
	orderNo := strings.TrimSpace(c.Params("order_no"))
	var p sjPayload
	if err := c.BodyParser(&p); err != nil {
		return sjError(c, 400, "Invalid payload", err)
	}
	return h.saveSJ(c, orderNo, "", p)
}

func (h *ShippingController) UpdateSuratJalan(c *fiber.Ctx) error {
	var p sjPayload
	if err := c.BodyParser(&p); err != nil {
		return sjError(c, 400, "Invalid payload", err)
	}
	var header models.SuratJalanHeader
	if err := h.DB.Where("sj_no = ?", c.Params("sj_no")).First(&header).Error; err != nil {
		return sjError(c, 404, "SJ not found", err)
	}
	return h.saveSJ(c, header.OrderNo, header.SJNo, p)
}

func (h *ShippingController) saveSJ(
	c *fiber.Ctx,
	orderNo, sjNo string,
	p sjPayload,
) error {

	if len(p.Items) == 0 {
		return sjError(c, 400, "Select at least one DO and package", nil)
	}

	tx := h.DB.Begin()
	if tx.Error != nil {
		return sjError(c, 500, "Could not start transaction", tx.Error)
	}

	header, err := h.saveSJTx(c, tx, orderNo, sjNo, p)
	if err != nil {
		tx.Rollback()
		return err
	}

	if err := tx.Commit().Error; err != nil {
		tx.Rollback()
		return sjError(c, 500, "Failed to commit SJ", err)
	}

	return c.Status(201).JSON(fiber.Map{
		"success": true,
		"message": "SJ draft saved; packages reserved",
		"data": fiber.Map{
			"sj_no":  header.SJNo,
			"status": header.Status,
		},
	})
}

func (h *ShippingController) saveSJTx(
	c *fiber.Ctx,
	tx *gorm.DB,
	orderNo, sjNo string,
	p sjPayload,
) (*models.SuratJalanHeader, error) {

	if len(p.Items) == 0 {
		return nil, sjError(c, 400, "Select at least one DO and package", nil)
	}

	var order models.OrderHeader

	if err := tx.Where("order_no = ?", orderNo).
		First(&order).Error; err != nil {

		return nil, sjError(c, 404, "SPK not found", err)
	}

	var header models.SuratJalanHeader

	// =========================================
	// LOAD EXISTING DRAFT OR CREATE NEW SJ
	// =========================================

	if sjNo != "" {

		if err := tx.Where("sj_no = ?", sjNo).
			First(&header).Error; err != nil {

			return nil, sjError(c, 404, "SJ not found", err)
		}

		if header.Status != "DRAFT" {
			return nil, sjError(c, 400, "Only DRAFT SJ can be edited", nil)
		}

		if err := tx.Unscoped().
			Where(
				"sj_detail_id IN (SELECT id FROM surat_jalan_details WHERE sj_id = ?)",
				header.ID,
			).
			Delete(&models.SuratJalanPackage{}).Error; err != nil {

			return nil, sjError(c, 500, "Failed to replace package allocations", err)
		}

		if err := tx.Unscoped().
			Where("sj_id = ?", header.ID).
			Delete(&models.SuratJalanDetail{}).Error; err != nil {

			return nil, sjError(c, 500, "Failed to replace SJ details", err)
		}

	} else {

		sjNoGenerated, genErr := nextSJNo(tx, time.Now())
		if genErr != nil {
			return nil, sjError(c, 500, "Failed to generate SJ number", genErr)
		}

		header = models.SuratJalanHeader{
			SJNo:      sjNoGenerated,
			OrderID:   sjID(order.ID),
			OrderNo:   order.OrderNo,
			Status:    "DRAFT",
			CreatedBy: sjUserID(c),
			CreatedAt: time.Now(),
		}
	}

	// =========================================
	// HEADER DATA
	// =========================================

	date := time.Now()

	if p.SJDate != "" {
		parsed, err := time.Parse("2006-01-02", p.SJDate)
		if err != nil {
			return nil, sjError(c, 400, "sj_date must use YYYY-MM-DD", err)
		}

		date = parsed
	}

	header.SJDate = date
	header.Driver = p.Driver
	header.DriverPhone = p.DriverPhone
	header.TruckType = p.TruckType
	header.TruckSize = p.TruckSize
	header.TruckNo = p.TruckNo
	header.TransporterCode = p.TransporterCode
	header.TransporterName = p.TransporterName
	header.Remarks = p.Remarks
	header.UpdatedBy = sjUserID(c)
	header.UpdatedAt = time.Now()

	if sjNo == "" {

		if err := tx.Create(&header).Error; err != nil {
			return nil, sjError(c, 500, "Failed to create SJ header", err)
		}

	} else {

		if err := tx.Save(&header).Error; err != nil {
			return nil, sjError(c, 500, "Failed to update SJ header", err)
		}
	}

	// =========================================
	// LOAD SPK DETAILS
	// =========================================

	var orderDetails []models.OrderDetail

	if err := tx.Where("order_id = ?", order.ID).
		Find(&orderDetails).Error; err != nil {

		return nil, sjError(c, 500, "Failed to load SPK DOs", err)
	}

	detailByID := make(map[string]models.OrderDetail)

	for _, d := range orderDetails {
		detailByID[sjID(d.ID)] = d
	}

	// =========================================
	// PROCESS SELECTED DO AND PACKAGES
	// =========================================

	seen := make(map[uint64]bool)

	for _, selection := range p.Items {

		detail, ok := detailByID[selection.OrderDetailID]

		if !ok || detail.OutboundNo != selection.OutboundNo {
			return nil, sjError(c, 400, "Selected DO does not belong to this SPK", nil)
		}

		if len(selection.PackageIDs) == 0 {
			return nil, sjError(c, 400, "Each selected DO must contain at least one package", nil)
		}

		sd := models.SuratJalanDetail{
			SJID:            header.ID,
			OrderID:         uint64(detail.OrderID),
			OrderDetailID:   selection.OrderDetailID,
			OutboundID:      sjID(detail.OutboundID),
			OutboundNo:      detail.OutboundNo,
			ShipmentID:      detail.ShipmentID,
			DeliveryTo:      detail.DelivTo,
			DeliveryToName:  detail.DelivToName,
			DeliveryAddress: detail.DelivAddress,
			DeliveryCity:    detail.DelivCity,
			CreatedAt:       time.Now(),
		}

		if err := tx.Create(&sd).Error; err != nil {
			return nil, sjError(c, 500, "Failed to create SJ DO detail", err)
		}

		// =====================================
		// PACKAGE ALLOCATION
		// =====================================

		for _, packageID := range selection.PackageIDs {

			if seen[packageID] {
				return nil, sjError(c, 400, "Duplicate package ID in request", nil)
			}

			seen[packageID] = true

			var barcode models.OutboundBarcode

			if err := tx.Where(
				"id = ? AND outbound_no = ?",
				packageID,
				detail.OutboundNo,
			).First(&barcode).Error; err != nil {

				return nil, sjError(c, 400, "Package does not belong to selected DO", err)
			}

			allocation := models.SuratJalanPackage{
				SJDetailID:        sd.ID,
				OrderID:           sd.OrderID,
				OutboundBarcodeID: uint64(barcode.ID),
				OutboundID:        uint64(barcode.OutboundId),
				Quantity:          barcode.Quantity,
				ItemID:            uint64(barcode.ItemID),
				IsActive:          true,
				CreatedAt:         time.Now(),
			}

			if err := tx.Create(&allocation).Error; err != nil {
				return nil, sjError(c, 500, "Package already reserved by another active SJ", err)
			}
		}

		// =====================================
		// UPDATE SPK DO SUMMARY
		// =====================================

		if err := h.updateOrderDetailFromSJ(
			tx,
			uint(detail.ID),
			sjUserID(c),
		); err != nil {

			return nil, sjError(c, 500, "Failed to update SPK DO summary", err)
		}
	}

	return &header, nil
}

// func (h *ShippingController) saveSJ(c *fiber.Ctx, orderNo, sjNo string, p sjPayload) error {
// 	if len(p.Items) == 0 {
// 		return sjError(c, 400, "Select at least one DO and package", nil)
// 	}
// 	tx := h.DB.Begin()
// 	if tx.Error != nil {
// 		return sjError(c, 500, "Could not start transaction", tx.Error)
// 	}
// 	defer func() {
// 		if r := recover(); r != nil {
// 			tx.Rollback()
// 		}
// 	}()
// 	var order models.OrderHeader
// 	if err := tx.Where("order_no = ?", orderNo).First(&order).Error; err != nil {
// 		tx.Rollback()
// 		return sjError(c, 404, "SPK not found", err)
// 	}
// 	var header models.SuratJalanHeader
// 	if sjNo != "" {
// 		if err := tx.Where("sj_no = ?", sjNo).First(&header).Error; err != nil {
// 			tx.Rollback()
// 			return sjError(c, 404, "SJ not found", err)
// 		}
// 		if header.Status != "DRAFT" {
// 			tx.Rollback()
// 			return sjError(c, 500, "Only DRAFT SJ can be edited", nil)
// 		}
// 		if err := tx.Unscoped().
// 			Where("sj_detail_id IN (SELECT id FROM surat_jalan_details WHERE sj_id = ?)", header.ID).
// 			Delete(&models.SuratJalanPackage{}).Error; err != nil {
// 			tx.Rollback()
// 			return sjError(c, 500, "Failed to replace package allocations", err)
// 		}
// 		if err := tx.Unscoped().Where("sj_id = ?", header.ID).Delete(&models.SuratJalanDetail{}).Error; err != nil {
// 			tx.Rollback()
// 			return sjError(c, 500, "Failed to replace SJ details", err)
// 		}
// 	} else {
// 		sjNoGenerated, genErr := nextSJNo(tx, time.Now())
// 		if genErr != nil {
// 			tx.Rollback()
// 			return sjError(c, 500, "Failed to generate SJ number", genErr)
// 		}

// 		fmt.Printf("[SJ DEBUG] Generated SJ Number: %s\n", sjNoGenerated)

// 		header = models.SuratJalanHeader{
// 			SJNo:      sjNoGenerated,
// 			OrderID:   sjID(order.ID),
// 			OrderNo:   order.OrderNo,
// 			Status:    "DRAFT",
// 			CreatedBy: sjUserID(c),
// 			CreatedAt: time.Now(),
// 		}
// 	}
// 	date := time.Now()
// 	if p.SJDate != "" {
// 		parsed, err := time.Parse("2006-01-02", p.SJDate)
// 		if err != nil {
// 			tx.Rollback()
// 			return sjError(c, 400, "sj_date must use YYYY-MM-DD", err)
// 		}
// 		date = parsed
// 	}
// 	header.SJDate = date
// 	header.Driver = p.Driver
// 	header.DriverPhone = p.DriverPhone
// 	header.TruckType = p.TruckType
// 	header.TruckSize = p.TruckSize
// 	header.TruckNo = p.TruckNo
// 	header.TransporterCode = p.TransporterCode
// 	header.TransporterName = p.TransporterName
// 	header.Remarks = p.Remarks
// 	header.UpdatedBy = sjUserID(c)
// 	header.UpdatedAt = time.Now()
// 	if sjNo == "" {
// 		if err := tx.Create(&header).Error; err != nil {
// 			tx.Rollback()
// 			return sjError(c, 500, "Failed to create SJ header", err)
// 		}
// 	} else if err := tx.Save(&header).Error; err != nil {
// 		tx.Rollback()
// 		return sjError(c, 500, "Failed to update SJ header", err)
// 	}
// 	var orderDetails []models.OrderDetail
// 	if err := tx.Where("order_id = ?", order.ID).Find(&orderDetails).Error; err != nil {
// 		tx.Rollback()
// 		return sjError(c, 500, "Failed to load SPK DOs", err)
// 	}
// 	detailByID := map[string]models.OrderDetail{}
// 	for _, d := range orderDetails {
// 		detailByID[sjID(d.ID)] = d
// 	}
// 	seen := map[uint64]bool{}
// 	for _, selection := range p.Items {
// 		detail, ok := detailByID[selection.OrderDetailID]
// 		if !ok || detail.OutboundNo != selection.OutboundNo {
// 			tx.Rollback()
// 			return sjError(c, 400, "Selected DO does not belong to this SPK", nil)
// 		}
// 		if len(selection.PackageIDs) == 0 {
// 			tx.Rollback()
// 			return sjError(c, 400, "Each selected DO must contain at least one package", nil)
// 		}
// 		sd := models.SuratJalanDetail{
// 			SJID:            header.ID,
// 			OrderID:         uint64(detail.OrderID),
// 			OrderDetailID:   selection.OrderDetailID,
// 			OutboundID:      sjID(detail.OutboundID),
// 			OutboundNo:      detail.OutboundNo,
// 			ShipmentID:      detail.ShipmentID,
// 			DeliveryTo:      detail.DelivTo,
// 			DeliveryToName:  detail.DelivToName,
// 			DeliveryAddress: detail.DelivAddress,
// 			DeliveryCity:    detail.DelivCity,
// 			CreatedAt:       time.Now(),
// 		}
// 		if err := tx.Create(&sd).Error; err != nil {
// 			tx.Rollback()
// 			return sjError(c, 500, "Failed to create SJ DO detail", err)
// 		}
// 		for _, packageID := range selection.PackageIDs {
// 			if seen[packageID] {
// 				tx.Rollback()
// 				return sjError(c, 400, "Duplicate package ID in request", nil)
// 			}
// 			seen[packageID] = true
// 			var barcode models.OutboundBarcode
// 			if err := tx.Where("id = ? AND outbound_no = ?", packageID, detail.OutboundNo).First(&barcode).Error; err != nil {
// 				tx.Rollback()
// 				return sjError(c, 400, "Package does not belong to selected DO", err)
// 			}
// 			allocation := models.SuratJalanPackage{
// 				SJDetailID:        sd.ID,
// 				OrderID:           sd.OrderID,
// 				OutboundBarcodeID: uint64(barcode.ID),
// 				OutboundID:        uint64(barcode.OutboundId),
// 				Quantity:          barcode.Quantity,
// 				ItemID:            uint64(barcode.ItemID),
// 				IsActive:          true,
// 				CreatedAt:         time.Now(),
// 			}
// 			if err := tx.Create(&allocation).Error; err != nil {
// 				tx.Rollback()
// 				return sjError(c, 500, "Package already reserved by another active SJ", err)
// 			}
// 		}

// 		if err := h.updateOrderDetailFromSJ(
// 			tx,
// 			uint(detail.ID),
// 			sjUserID(c),
// 		); err != nil {
// 			tx.Rollback()
// 			return sjError(c, 500, "Failed to update SPK DO summary", err)
// 		}
// 	}

// 	if err := tx.Commit().Error; err != nil {
// 		return sjError(c, 500, "Failed to commit SJ", err)
// 	}
// 	return c.Status(201).JSON(fiber.Map{"success": true, "message": "SJ draft saved; packages reserved", "data": fiber.Map{"sj_no": header.SJNo, "status": header.Status}})
// }

func (h *ShippingController) updateOrderDetailFromSJ(
	tx *gorm.DB,
	orderDetailID uint,
	userID int,
) error {

	type SJSummary struct {
		TotalKoli int64   `gorm:"column:total_koli"`
		TotalItem int64   `gorm:"column:total_item"`
		TotalQty  float64 `gorm:"column:total_qty"`
		TotalCBM  float64 `gorm:"column:total_cbm"`
	}

	var summary SJSummary

	err := tx.Table("surat_jalan_packages AS sjp").
		Select(`
            COALESCE(
                SUM(
                    CASE
                        WHEN ob.pcs_per_carton > 0
                        THEN CEILING(
                            ob.quantity / ob.pcs_per_carton
                        )
                        ELSE 0
                    END
                ), 0
            ) AS total_koli,

            COUNT(DISTINCT ob.item_id) AS total_item,

            COALESCE(
                SUM(ob.quantity), 0
            ) AS total_qty,

            COALESCE(
                SUM(
                    CASE
                        WHEN ob.pcs_per_carton > 0
                        THEN
                            CEILING(
                                ob.quantity / ob.pcs_per_carton
                            ) * COALESCE(p.cbm_per_carton, 0)
                        ELSE 0
                    END
                ), 0
            ) AS total_cbm
        `).
		Joins(`
            INNER JOIN surat_jalan_details AS sjd
                ON sjd.id = sjp.sj_detail_id
        `).
		Joins(`
            INNER JOIN surat_jalan_headers AS sjh
                ON sjh.id = sjd.sj_id
        `).
		Joins(`
            INNER JOIN outbound_barcodes AS ob
                ON ob.id = sjp.outbound_barcode_id
        `).
		Joins(`
            LEFT JOIN products AS p
                ON p.id = ob.item_id
        `).
		Where("sjd.order_detail_id = ?", orderDetailID).
		Where("sjp.is_active = ?", true).
		Where("sjh.status NOT IN ?", []string{"CANCELLED", "RETURNED_HOLD"}).
		Scan(&summary).Error

	if err != nil {
		return err
	}

	return tx.Model(&models.OrderDetail{}).
		Where("id = ?", orderDetailID).
		Updates(map[string]interface{}{
			"qty_koli_sj":   summary.TotalKoli,
			"total_item_sj": summary.TotalItem,
			"total_qty_sj":  summary.TotalQty,
			"total_cbm_sj":  summary.TotalCBM,
			"updated_at":    time.Now(),
			"updated_by":    userID,
		}).Error
}

// DeleteSuratJalan permanently deletes a DRAFT SJ and its child rows.
func (h *ShippingController) DeleteSuratJalan(c *fiber.Ctx) error {
	tx := h.DB.Begin()
	if tx.Error != nil {
		return sjError(c, 500, "Could not start transaction", tx.Error)
	}
	var header models.SuratJalanHeader
	if err := tx.Where("sj_no = ?", c.Params("sj_no")).First(&header).Error; err != nil {
		tx.Rollback()
		return sjError(c, 404, "SJ not found", err)
	}
	if header.Status != "DRAFT" {
		tx.Rollback()
		return sjError(c, 409, "Only DRAFT SJ can be deleted", nil)
	}
	if err := tx.Unscoped().
		Where("sj_detail_id IN (SELECT id FROM surat_jalan_details WHERE sj_id = ?)", header.ID).
		Delete(&models.SuratJalanPackage{}).Error; err != nil {
		tx.Rollback()
		return sjError(c, 500, "Failed to delete package allocations", err)
	}
	if err := tx.Unscoped().Where("sj_id = ?", header.ID).Delete(&models.SuratJalanDetail{}).Error; err != nil {
		tx.Rollback()
		return sjError(c, 500, "Failed to delete SJ details", err)
	}
	if err := tx.Unscoped().Delete(&header).Error; err != nil {
		tx.Rollback()
		return sjError(c, 500, "Failed to delete SJ header", err)
	}
	if err := tx.Commit().Error; err != nil {
		return sjError(c, 500, "Failed to commit deletion", err)
	}
	return c.JSON(fiber.Map{"success": true, "message": "SJ permanently deleted"})
}

func (h *ShippingController) GetSuratJalanDetail(c *fiber.Ctx) error {
	var header models.SuratJalanHeader
	if err := h.DB.Where("sj_no = ?", c.Params("sj_no")).First(&header).Error; err != nil {
		return sjError(c, 404, "SJ not found", err)
	}
	var details []models.SuratJalanDetail
	if err := h.DB.Where("sj_id = ?", header.ID).Order("id").Find(&details).Error; err != nil {
		return sjError(c, 500, "Failed to get SJ details", err)
	}
	type row struct {
		models.SuratJalanDetail
		QtyKoliPerDO int64                    `json:"qty_koli_per_do"`
		Packages     []models.OutboundBarcode `json:"packages"`
	}
	rows := make([]row, 0, len(details))
	var latestReturn models.SuratJalanEvent
	_ = h.DB.Where("sj_id = ? AND event_type = ?", header.ID, "RETURNED_TO_WAREHOUSE").Order("id DESC").First(&latestReturn).Error
	var returnedPackageIDs []uint64
	if latestReturn.PackageIDs != "" {
		_ = json.Unmarshal([]byte(latestReturn.PackageIDs), &returnedPackageIDs)
	}
	for _, d := range details {
		var allocations []models.SuratJalanPackage
		if err := h.DB.
			Where("sj_detail_id = ? AND is_active = 1", d.ID).
			Find(&allocations).Error; err != nil {
			return sjError(c, 500, "Failed to get package allocations", err)
		}
		ids := make([]uint64, 0, len(allocations))
		for _, a := range allocations {
			ids = append(ids, a.OutboundBarcodeID)
		}
		var pkgs []models.OutboundBarcode
		if len(ids) > 0 {
			if err := h.DB.Preload("Product").Where("id IN ?", ids).Find(&pkgs).Error; err != nil {
				return sjError(c, 500, "Failed to load package rows", err)
			}
		} else if len(returnedPackageIDs) > 0 {
			if err := h.DB.Preload("Product").Where("id IN ? AND outbound_no = ?", returnedPackageIDs, d.OutboundNo).Find(&pkgs).Error; err != nil {
				return sjError(c, 500, "Failed to load returned package rows", err)
			}
		}

		var orderDetail models.OrderDetail
		if err := h.DB.Where("id = ?", d.OrderDetailID).First(&orderDetail).Error; err != nil {
			return sjError(c, 500, "Failed to load SPK DO summary", err)
		}
		rows = append(rows, row{SuratJalanDetail: d, QtyKoliPerDO: int64(orderDetail.QtyKoli), Packages: pkgs})
	}
	return c.JSON(fiber.Map{"success": true, "data": fiber.Map{"header": header, "items": rows}})
}

func (h *ShippingController) ReleaseSuratJalan(c *fiber.Ctx) error {
	tx := h.DB.Begin()
	if tx.Error != nil {
		return sjError(c, 500, "Could not start transaction", tx.Error)
	}
	var hrow models.SuratJalanHeader
	if err := tx.Where("sj_no = ?", c.Params("sj_no")).First(&hrow).Error; err != nil {
		tx.Rollback()
		return sjError(c, 404, "SJ not found", err)
	}
	if hrow.Status != "DRAFT" {
		tx.Rollback()
		return sjError(c, 409, "Only DRAFT SJ can be released", nil)
	}
	var order models.OrderHeader
	if err := tx.Select("id", "order_no", "status").Where("order_no = ?", hrow.OrderNo).First(&order).Error; err != nil {
		tx.Rollback()
		return sjError(c, 404, "Work Order for this delivery note was not found", err)
	}
	if !strings.EqualFold(strings.TrimSpace(order.Status), "loaded") {
		tx.Rollback()
		return sjError(c, 409, "The Work Order must be Loaded before its delivery note can be released", nil)
	}
	res := tx.Model(&models.SuratJalanHeader{}).
		Where("id = ? AND status = ?", hrow.ID, "DRAFT").
		Updates(map[string]interface{}{
			"status":     "RELEASED",
			"updated_at": time.Now(),
			"updated_by": sjUserID(c),
		})
	if res.Error != nil {
		tx.Rollback()
		return sjError(c, 500, "Failed to release SJ", res.Error)
	}
	if res.RowsAffected == 0 {
		tx.Rollback()
		return sjError(c, 500, "SJ status changed; reload and retry", nil)
	}
	hrow.Status = "RELEASED"
	if err := h.recordSJEvent(tx, hrow, "RELEASED", "", nil, sjUserID(c)); err != nil {
		tx.Rollback()
		return sjError(c, 500, "Failed to record release audit event", err)
	}
	if err := tx.Commit().Error; err != nil {
		return sjError(c, 500, "Failed to commit release", err)
	}
	return c.JSON(fiber.Map{"success": true, "message": "SJ released"})
}

func (h *ShippingController) CancelSuratJalan(c *fiber.Ctx) error {
	tx := h.DB.Begin()
	var header models.SuratJalanHeader
	if err := tx.Where("sj_no = ?", c.Params("sj_no")).First(&header).Error; err != nil {
		tx.Rollback()
		return sjError(c, 404, "SJ not found", err)
	}
	if header.Status == "CANCELLED" {
		tx.Rollback()
		return c.JSON(fiber.Map{"success": true, "message": "SJ already cancelled"})
	}
	if header.Status != "DRAFT" {
		tx.Rollback()
		return sjError(c, 409, "Only DRAFT SJ can be cancelled. Released shipments must use the failed-delivery and warehouse-return workflow.", nil)
	}
	statusResult := tx.Model(&models.SuratJalanHeader{}).Where("id = ? AND status = ?", header.ID, "DRAFT").Updates(map[string]interface{}{"status": "CANCELLED", "updated_at": time.Now(), "updated_by": sjUserID(c)})
	if statusResult.Error != nil || statusResult.RowsAffected == 0 {
		tx.Rollback()
		if statusResult.Error != nil {
			return sjError(c, 500, "Failed to cancel SJ", statusResult.Error)
		}
		return sjError(c, 409, "SJ status changed; reload and retry", nil)
	}
	var packageIDs []uint64
	if err := tx.Table("surat_jalan_packages sjp").Joins("JOIN surat_jalan_details sjd ON sjd.id = sjp.sj_detail_id").Where("sjd.sj_id = ?", header.ID).Pluck("sjp.outbound_barcode_id", &packageIDs).Error; err != nil {
		tx.Rollback()
		return sjError(c, 500, "Failed to read package reservations", err)
	}
	if err := tx.Unscoped().
		Where("sj_detail_id IN (SELECT id FROM surat_jalan_details WHERE sj_id = ?)", header.ID).
		Delete(&models.SuratJalanPackage{}).Error; err != nil {
		tx.Rollback()
		return sjError(c, 500, "Failed to release package reservations", err)
	}
	if err := h.recordSJEvent(tx, header, "CANCELLED", "Draft cancelled before dispatch", packageIDs, sjUserID(c)); err != nil {
		tx.Rollback()
		return sjError(c, 500, "Failed to record cancellation", err)
	}
	if err := tx.Commit().Error; err != nil {
		return sjError(c, 500, "Failed to commit cancellation", err)
	}
	return c.JSON(fiber.Map{"success": true, "message": "SJ cancelled; package reservations released"})
}

// MarkSuratJalanDelivered marks a released SJ as delivered. Allocations remain active permanently.
func (h *ShippingController) MarkSuratJalanDelivered(c *fiber.Ctx) error {
	var payload struct {
		OccurredAt string `json:"occurred_at"`
		Recipient  string `json:"recipient"`
	}
	if err := c.BodyParser(&payload); err != nil {
		return sjError(c, 400, "Invalid delivery confirmation payload", err)
	}
	recipient := strings.TrimSpace(payload.Recipient)
	if recipient == "" || len(recipient) > 150 {
		return sjError(c, 400, "Enter the recipient name (maximum 150 characters)", nil)
	}
	deliveredAt, err := parseShippingDateTime(payload.OccurredAt)
	if err != nil {
		return sjError(c, 400, "Enter the actual delivery date and time", err)
	}
	if deliveredAt.After(time.Now().Add(5 * time.Minute)) {
		return sjError(c, 400, "Delivery date and time cannot be in the future", nil)
	}
	tx := h.DB.Begin()
	if tx.Error != nil {
		return sjError(c, 500, "Could not start transaction", tx.Error)
	}
	var header models.SuratJalanHeader
	if err := tx.Where("sj_no = ?", c.Params("sj_no")).First(&header).Error; err != nil {
		tx.Rollback()
		return sjError(c, 404, "SJ not found", err)
	}
	if header.Status != "RELEASED" {
		tx.Rollback()
		return sjError(c, 409, "Only RELEASED SJ can be marked delivered", nil)
	}
	now := time.Now()
	res := tx.Model(&models.SuratJalanHeader{}).
		Where("id = ? AND status = ?", header.ID, "RELEASED").
		Updates(map[string]interface{}{"status": "DELIVERED", "delivered_at": deliveredAt, "delivered_by": sjUserID(c), "delivery_recipient": recipient, "updated_at": now, "updated_by": sjUserID(c)})
	if res.Error != nil {
		tx.Rollback()
		return sjError(c, 500, "Failed to mark SJ delivered", res.Error)
	}
	if res.RowsAffected == 0 {
		tx.Rollback()
		return sjError(c, 500, "Only RELEASED SJ can be marked delivered", nil)
	}
	header.Status = "DELIVERED"
	header.DeliveredAt = &deliveredAt
	header.DeliveryRecipient = recipient
	if err := h.recordSJEventAt(tx, header, "DELIVERED", "Received by: "+recipient, nil, sjUserID(c), &deliveredAt); err != nil {
		tx.Rollback()
		return sjError(c, 500, "Failed to record delivery audit event", err)
	}
	if err := tx.Commit().Error; err != nil {
		return sjError(c, 500, "Failed to commit delivery", err)
	}
	return c.JSON(fiber.Map{"success": true, "message": "SJ marked as delivered"})
}

func (h *ShippingController) recordSJEvent(db *gorm.DB, header models.SuratJalanHeader, eventType, reason string, packageIDs []uint64, actorID int) error {
	return h.recordSJEventAt(db, header, eventType, reason, packageIDs, actorID, nil)
}

func (h *ShippingController) recordSJEventAt(db *gorm.DB, header models.SuratJalanHeader, eventType, reason string, packageIDs []uint64, actorID int, occurredAt *time.Time) error {
	ids, err := json.Marshal(packageIDs)
	if err != nil {
		return err
	}
	return db.Create(&models.SuratJalanEvent{SJID: header.ID, SJNo: header.SJNo, EventType: eventType, Reason: reason, PackageIDs: string(ids), OccurredAt: occurredAt, ActorID: actorID, CreatedAt: time.Now()}).Error
}

func parseShippingDateTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, fmt.Errorf("occurred_at is required")
	}
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed, nil
	}
	location, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		location = time.FixedZone("WIB", 7*60*60)
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05"} {
		if parsed, parseErr := time.ParseInLocation(layout, value, location); parseErr == nil {
			return parsed, nil
		}
	}
	return time.Time{}, fmt.Errorf("use a local date and time or RFC3339 timestamp")
}

func (h *ShippingController) MarkSuratJalanFailed(c *fiber.Ctx) error {
	var payload struct {
		Code       string `json:"code"`
		Reason     string `json:"reason"`
		OccurredAt string `json:"occurred_at"`
	}
	if err := c.BodyParser(&payload); err != nil {
		return sjError(c, 400, "Invalid payload", err)
	}
	reason := strings.TrimSpace(payload.Reason)
	code := strings.ToUpper(strings.TrimSpace(payload.Code))
	allowedFailureCodes := map[string]bool{"RECIPIENT_UNAVAILABLE": true, "ADDRESS_NOT_FOUND": true, "RECIPIENT_REFUSED": true, "ACCESS_RESTRICTED": true, "DELIVERY_DAMAGED": true, "OTHER": true}
	if !allowedFailureCodes[code] || len([]rune(reason)) < 3 || len([]rune(reason)) > 1000 {
		return sjError(c, 400, "Select a failure reason and provide a note between 3 and 1000 characters", nil)
	}
	failedAt, err := parseShippingDateTime(payload.OccurredAt)
	if err != nil {
		return sjError(c, 400, "Enter the actual delivery failure date and time", err)
	}
	if failedAt.After(time.Now().Add(5 * time.Minute)) {
		return sjError(c, 400, "Delivery failure time cannot be in the future", nil)
	}
	tx := h.DB.Begin()
	if tx.Error != nil {
		return sjError(c, 500, "Could not start transaction", tx.Error)
	}
	var header models.SuratJalanHeader
	if err := tx.Where("sj_no = ?", c.Params("sj_no")).First(&header).Error; err != nil {
		tx.Rollback()
		return sjError(c, 404, "SJ not found", err)
	}
	if header.Status != "RELEASED" {
		tx.Rollback()
		return sjError(c, 409, "Only RELEASED SJ can be marked as failed", nil)
	}
	now := time.Now()
	failedResult := tx.Model(&models.SuratJalanHeader{}).Where("id = ? AND status = ?", header.ID, "RELEASED").Updates(map[string]interface{}{"status": "DELIVERY_FAILED", "failure_code": code, "failure_reason": reason, "failed_at": failedAt, "failed_by": sjUserID(c), "updated_at": now, "updated_by": sjUserID(c)})
	if failedResult.Error != nil || failedResult.RowsAffected == 0 {
		tx.Rollback()
		if failedResult.Error != nil {
			return sjError(c, 500, "Failed to record delivery failure", failedResult.Error)
		}
		return sjError(c, 409, "SJ status changed; reload and retry", nil)
	}
	header.Status = "DELIVERY_FAILED"
	if err := h.recordSJEventAt(tx, header, "DELIVERY_FAILED", code+": "+reason, nil, sjUserID(c), &failedAt); err != nil {
		tx.Rollback()
		return sjError(c, 500, "Failed to record audit event", err)
	}
	if err := tx.Commit().Error; err != nil {
		return sjError(c, 500, "Failed to commit delivery failure", err)
	}
	return c.JSON(fiber.Map{"success": true, "message": "Delivery failure recorded. Packages remain reserved until warehouse return is confirmed."})
}

func (h *ShippingController) ConfirmSuratJalanReturn(c *fiber.Ctx) error {
	var payload struct {
		Reason   string `json:"reason"`
		SkipScan bool   `json:"skip_scan"`
	}
	if err := c.BodyParser(&payload); err != nil {
		return sjError(c, 400, "Invalid payload", err)
	}
	if len([]rune(strings.TrimSpace(payload.Reason))) < 3 || len([]rune(strings.TrimSpace(payload.Reason))) > 1000 {
		return sjError(c, 400, "Warehouse return condition/notes must be between 3 and 1000 characters", nil)
	}
	tx := h.DB.Begin()
	if tx.Error != nil {
		return sjError(c, 500, "Could not start transaction", tx.Error)
	}
	var header models.SuratJalanHeader
	if err := tx.Where("sj_no = ?", c.Params("sj_no")).First(&header).Error; err != nil {
		tx.Rollback()
		return sjError(c, 404, "SJ not found", err)
	}
	if header.Status != "DELIVERY_FAILED" {
		tx.Rollback()
		return sjError(c, 409, "Only a failed delivery can be returned to warehouse", nil)
	}
	var expected []uint64
	if err := tx.Table("surat_jalan_packages sjp").Joins("JOIN surat_jalan_details sjd ON sjd.id = sjp.sj_detail_id").Where("sjd.sj_id = ? AND sjp.is_active = ?", header.ID, true).Pluck("sjp.outbound_barcode_id", &expected).Error; err != nil {
		tx.Rollback()
		return sjError(c, 500, "Failed to load reserved package IDs", err)
	}
	if len(expected) == 0 {
		tx.Rollback()
		return sjError(c, 409, "This failed delivery has no active package reservations to return", nil)
	}
	packageIDs := append([]uint64(nil), expected...)
	returnReason := strings.TrimSpace(payload.Reason)
	if payload.SkipScan {
		returnReason = "PACKAGE SCAN BYPASSED BY WAREHOUSE OPERATOR: " + returnReason
	} else {
		var scanEvents []models.SuratJalanEvent
		if err := tx.Where("sj_id = ? AND event_type = ?", header.ID, "RETURN_PACKAGE_SCANNED").Find(&scanEvents).Error; err != nil {
			tx.Rollback()
			return sjError(c, 500, "Failed to load warehouse scan records", err)
		}
		seen := map[uint64]bool{}
		for _, scanEvent := range scanEvents {
			var ids []uint64
			if err := json.Unmarshal([]byte(scanEvent.PackageIDs), &ids); err != nil {
				tx.Rollback()
				return sjError(c, 500, "Invalid warehouse scan audit record", err)
			}
			for _, id := range ids {
				seen[id] = true
			}
		}
		if len(expected) != len(seen) {
			tx.Rollback()
			return sjError(c, 409, "Scanned package count does not match this SJ. Reconcile every package or explicitly bypass scanning.", nil)
		}
		for _, id := range expected {
			if !seen[id] {
				tx.Rollback()
				return sjError(c, 409, "A reserved package is missing from the return scan", nil)
			}
		}
		packageIDs = make([]uint64, 0, len(seen))
		for id := range seen {
			packageIDs = append(packageIDs, id)
		}
	}
	if err := h.recordSJEvent(tx, header, "RETURNED_TO_WAREHOUSE", returnReason, packageIDs, sjUserID(c)); err != nil {
		tx.Rollback()
		return sjError(c, 500, "Failed to record return audit event", err)
	}
	now := time.Now()
	returnResult := tx.Model(&models.SuratJalanHeader{}).Where("id = ? AND status = ?", header.ID, "DELIVERY_FAILED").Updates(map[string]interface{}{"status": "RETURNED_HOLD", "returned_at": now, "returned_by": sjUserID(c), "updated_at": now, "updated_by": sjUserID(c)})
	if returnResult.Error != nil || returnResult.RowsAffected == 0 {
		tx.Rollback()
		if returnResult.Error != nil {
			return sjError(c, 500, "Failed to confirm warehouse return", returnResult.Error)
		}
		return sjError(c, 409, "SJ status changed; reload and retry", nil)
	}
	var details []models.SuratJalanDetail
	if err := tx.Where("sj_id = ?", header.ID).Find(&details).Error; err != nil {
		tx.Rollback()
		return sjError(c, 500, "Failed to refresh SPK shipment totals", err)
	}
	for _, detail := range details {
		id, parseErr := strconv.ParseUint(detail.OrderDetailID, 10, 64)
		if parseErr != nil {
			tx.Rollback()
			return sjError(c, 500, "Invalid SPK detail reference", parseErr)
		}
		if err := h.updateOrderDetailFromSJ(tx, uint(id), sjUserID(c)); err != nil {
			tx.Rollback()
			return sjError(c, 500, "Failed to refresh SPK shipment totals", err)
		}
	}
	if err := tx.Commit().Error; err != nil {
		return sjError(c, 500, "Failed to commit warehouse return", err)
	}
	return c.JSON(fiber.Map{"success": true, "message": "Warehouse return recorded. Packages remain reserved until inspection approves redelivery."})
}

func (h *ShippingController) ApproveSuratJalanReturnForRedelivery(c *fiber.Ctx) error {
	var payload struct {
		Notes string `json:"notes"`
	}
	if err := c.BodyParser(&payload); err != nil {
		return sjError(c, 400, "Invalid payload", err)
	}
	notes := strings.TrimSpace(payload.Notes)
	if len([]rune(notes)) < 3 || len([]rune(notes)) > 1000 {
		return sjError(c, 400, "Inspection notes must be between 3 and 1000 characters", nil)
	}
	tx := h.DB.Begin()
	if tx.Error != nil {
		return sjError(c, 500, "Could not start transaction", tx.Error)
	}
	var header models.SuratJalanHeader
	if err := tx.Where("sj_no = ?", c.Params("sj_no")).First(&header).Error; err != nil {
		tx.Rollback()
		return sjError(c, 404, "SJ not found", err)
	}
	if header.Status != "RETURNED_HOLD" {
		tx.Rollback()
		return sjError(c, 409, "Only a warehouse return awaiting inspection can be approved", nil)
	}
	var returnedEvent models.SuratJalanEvent
	if err := tx.Where("sj_id = ? AND event_type = ?", header.ID, "RETURNED_TO_WAREHOUSE").First(&returnedEvent).Error; err != nil {
		tx.Rollback()
		return sjError(c, 409, "Warehouse return scan record is missing", err)
	}
	if err := h.recordSJEvent(tx, header, "RETURN_APPROVED_FOR_REDELIVERY", notes, nil, sjUserID(c)); err != nil {
		tx.Rollback()
		return sjError(c, 500, "Failed to record inspection decision", err)
	}
	if err := tx.Unscoped().Where("sj_detail_id IN (SELECT id FROM surat_jalan_details WHERE sj_id = ?)", header.ID).Delete(&models.SuratJalanPackage{}).Error; err != nil {
		tx.Rollback()
		return sjError(c, 500, "Failed to release returned package reservations", err)
	}
	result := tx.Model(&models.SuratJalanHeader{}).Where("id = ? AND status = ?", header.ID, "RETURNED_HOLD").Updates(map[string]interface{}{"status": "RETURNED", "updated_at": time.Now(), "updated_by": sjUserID(c)})
	if result.Error != nil || result.RowsAffected == 0 {
		tx.Rollback()
		if result.Error != nil {
			return sjError(c, 500, "Failed to approve return", result.Error)
		}
		return sjError(c, 409, "SJ status changed; reload and retry", nil)
	}
	var details []models.SuratJalanDetail
	if err := tx.Where("sj_id = ?", header.ID).Find(&details).Error; err != nil {
		tx.Rollback()
		return sjError(c, 500, "Failed to refresh SPK shipment totals", err)
	}
	for _, detail := range details {
		id, parseErr := strconv.ParseUint(detail.OrderDetailID, 10, 64)
		if parseErr != nil {
			tx.Rollback()
			return sjError(c, 500, "Invalid SPK detail reference", parseErr)
		}
		if err := h.updateOrderDetailFromSJ(tx, uint(id), sjUserID(c)); err != nil {
			tx.Rollback()
			return sjError(c, 500, "Failed to refresh SPK shipment totals", err)
		}
	}
	if err := tx.Commit().Error; err != nil {
		return sjError(c, 500, "Failed to commit return inspection", err)
	}
	return c.JSON(fiber.Map{"success": true, "message": "Return inspected and approved for redelivery. A new SPK can now be created."})
}

func (h *ShippingController) ScanSuratJalanReturnPackage(c *fiber.Ctx) error {
	var payload struct {
		Barcode string `json:"barcode"`
	}
	if err := c.BodyParser(&payload); err != nil {
		return sjError(c, 400, "Invalid payload", err)
	}
	barcode := strings.ToLower(strings.TrimSpace(payload.Barcode))
	if barcode == "" {
		return sjError(c, 400, "Scan a package or carton barcode", nil)
	}
	tx := h.DB.Begin()
	if tx.Error != nil {
		return sjError(c, 500, "Could not start transaction", tx.Error)
	}
	defer tx.Rollback()
	var header models.SuratJalanHeader
	if err := tx.Where("sj_no = ?", c.Params("sj_no")).First(&header).Error; err != nil {
		return sjError(c, 404, "SJ not found", err)
	}
	if header.Status != "DELIVERY_FAILED" {
		return sjError(c, 409, "Package return scans are accepted only for failed deliveries", nil)
	}
	var reservedIDs []uint64
	if err := tx.Table("surat_jalan_packages sjp").Joins("JOIN surat_jalan_details sjd ON sjd.id = sjp.sj_detail_id").Where("sjd.sj_id = ? AND sjp.is_active = ?", header.ID, true).Pluck("sjp.outbound_barcode_id", &reservedIDs).Error; err != nil {
		return sjError(c, 500, "Failed to load reserved package IDs", err)
	}
	if len(reservedIDs) == 0 {
		return sjError(c, 409, "This delivery note has no reserved packages", nil)
	}
	var packageRows []models.OutboundBarcode
	if err := tx.Where("id IN ?", reservedIDs).Find(&packageRows).Error; err != nil {
		return sjError(c, 500, "Failed to load package records", err)
	}
	groups := map[string][]uint64{}
	for _, pkg := range packageRows {
		carton := strings.TrimSpace(pkg.PackCtnNo)
		if carton == "" {
			carton = strings.TrimSpace(pkg.CartonCode)
		}
		if carton == "" {
			carton = fmt.Sprint(pkg.ID)
		}
		key := pkg.OutboundNo + "::" + carton
		groups[key] = append(groups[key], uint64(pkg.ID))
	}
	var matched [][]uint64
	for key, ids := range groups {
		parts := strings.SplitN(key, "::", 2)
		compound := []string{parts[0] + ":" + parts[1], parts[0] + "/" + parts[1], parts[0] + "#" + parts[1]}
		match := false
		for _, candidate := range compound {
			if strings.ToLower(candidate) == barcode {
				match = true
			}
		}
		for _, pkg := range packageRows {
			carton := strings.TrimSpace(pkg.PackCtnNo)
			if carton == "" {
				carton = strings.TrimSpace(pkg.CartonCode)
			}
			if carton == "" {
				carton = fmt.Sprint(pkg.ID)
			}
			if pkg.OutboundNo+"::"+carton == key && (strings.ToLower(strings.TrimSpace(pkg.BarcodeDataScan)) == barcode || strings.ToLower(strings.TrimSpace(pkg.DataScan)) == barcode) {
				match = true
			}
		}
		if match {
			matched = append(matched, ids)
		}
	}
	if len(matched) == 0 {
		// A carton sequence by itself is accepted only when it identifies exactly one carton on this SJ.
		for key, ids := range groups {
			parts := strings.SplitN(key, "::", 2)
			if strings.ToLower(parts[1]) == barcode {
				matched = append(matched, ids)
			}
		}
	}
	if len(matched) == 0 {
		return sjError(c, 400, "Barcode does not match a package/carton reserved by this delivery note", nil)
	}
	if len(matched) > 1 {
		return sjError(c, 409, "Barcode identifies multiple cartons; scan OUTBOUND-NO:CTN-NO", nil)
	}
	var previous []models.SuratJalanEvent
	if err := tx.Where("sj_id = ? AND event_type = ?", header.ID, "RETURN_PACKAGE_SCANNED").Find(&previous).Error; err != nil {
		return sjError(c, 500, "Failed to check prior scans", err)
	}
	scanned := map[uint64]bool{}
	for _, event := range previous {
		var ids []uint64
		if json.Unmarshal([]byte(event.PackageIDs), &ids) == nil {
			for _, id := range ids {
				scanned[id] = true
			}
		}
	}
	for _, id := range matched[0] {
		if scanned[id] {
			return sjError(c, 409, "This carton has already been scanned", nil)
		}
	}
	if err := h.recordSJEvent(tx, header, "RETURN_PACKAGE_SCANNED", "Warehouse return scan: "+strings.TrimSpace(payload.Barcode), matched[0], sjUserID(c)); err != nil {
		return sjError(c, 500, "Failed to record package scan", err)
	}
	if err := tx.Commit().Error; err != nil {
		return sjError(c, 500, "Failed to commit package scan", err)
	}
	return c.JSON(fiber.Map{"success": true, "message": "Carton scan recorded", "data": fiber.Map{"package_ids": matched[0]}})
}

func (h *ShippingController) GetSuratJalanEvents(c *fiber.Ctx) error {
	var events []models.SuratJalanEvent
	if err := h.DB.Where("sj_no = ?", c.Params("sj_no")).Order("id ASC").Find(&events).Error; err != nil {
		return sjError(c, 500, "Failed to load SJ audit history", err)
	}
	return c.JSON(fiber.Map{"success": true, "data": events})
}
