package controllers

import (
	"errors"
	"fiber-app/config"
	"fiber-app/models"
	"fiber-app/repositories"
	tms_service "fiber-app/services"
	integration_service "fiber-app/services/integration_service"
	"fiber-app/types"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type ShippingController struct {
	DB      *gorm.DB
	QueryDB *gorm.DB
}

type ListDNOpen struct {
	OutboundID     int     `json:"outbound_id"`
	DeliveryNumber string  `json:"delivery_number"`
	CustomerName   string  `json:"customer_name"`
	TotalItem      int     `json:"total_item"`
	TotalQty       int     `json:"total_qty"`
	Kubikasi       float64 `json:"kubikasi"`
	Volume         float64 `json:"volume"`
}

type OrderDetail struct {
	OrderID         int    `json:"order_id"`
	DeliveryNumber  string `json:"delivery_number"`
	DestinationCity string `json:"destination_city"`
	TotalQty        int    `json:"total_qty"`
	TotalItem       int    `json:"total_item"`
}

func NewShippingController(DB *gorm.DB, queryDB *gorm.DB) *ShippingController {
	return &ShippingController{DB: DB, QueryDB: queryDB}
}

func GenerateOrderNo(db *gorm.DB) (string, error) {
	prefix := "SPK"
	companyCode := "YM"
	now := time.Now()

	year := now.Format("06")  // 2 digit tahun
	month := now.Format("01") // 2 digit bulan

	// Hitung range awal dan akhir bulan ini
	firstOfMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local)
	firstOfNextMonth := firstOfMonth.AddDate(0, 1, 0)

	// Cari order terakhir yang dibuat di bulan ini
	var lastOrder models.OrderHeader
	err := db.Debug().
		Where("created_at >= ? AND created_at < ?", firstOfMonth, firstOfNextMonth).
		Order("order_no DESC").
		First(&lastOrder).Error

	fmt.Println("lastOrder:", lastOrder)

	var sequence int
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			sequence = 1
		} else {
			return "", err
		}
	} else {
		lastOrderNo := lastOrder.OrderNo
		if len(lastOrderNo) >= 4 {
			var lastSequence int
			fmt.Sscanf(lastOrderNo[len(lastOrderNo)-4:], "%d", &lastSequence)
			sequence = lastSequence + 1
		} else {
			sequence = 1
		}
	}

	orderNo := fmt.Sprintf("%s%s%s%s%04d", prefix, companyCode, year, month, sequence)
	return orderNo, nil
}

type OrderItem struct {
	ID           int               `json:"ID"`
	OutboundID   types.SnowflakeID `json:"outbound_id"`
	OutboundNo   string            `json:"outbound_no"`
	ShipmentID   string            `json:"shipment_id"`
	DelivTo      string            `json:"deliv_to"`
	DelivToName  string            `json:"deliv_to_name"`
	DelivAddress string            `json:"deliv_address"`
	DelivCity    string            `json:"deliv_city"`
	QtyKoli      int               `json:"qty_koli"`
	VasKoli      int               `json:"vas_koli"`
	TotalItem    int               `json:"total_item"`
	TotalQty     int               `json:"total_qty"`
	TotalCBM     float64           `json:"total_cbm"`
	Remarks      string            `json:"remarks"`
	OrderType    string            `json:"order_type"`

	DeliveryMode string `json:"delivery_mode"`

	DeliveryHubID *uint `json:"delivery_hub_id"`

	DeliveryHubCode    string `json:"delivery_hub_code"`
	DeliveryHubName    string `json:"delivery_hub_name"`
	DeliveryHubAddress string `json:"delivery_hub_address"`
	DeliveryHubCity    string `json:"delivery_hub_city"`
}

type Order struct {
	ID              types.SnowflakeID `json:"ID"`
	Driver          string            `json:"driver"`
	DriverPhone     string            `json:"driver_phone"`
	OrderDate       string            `json:"order_date"`
	OrderNo         string            `json:"order_no"`
	TransporterCode string            `json:"transporter_code"`
	TransporterName string            `json:"transporter_name"`
	TruckType       string            `json:"truck_type"`
	TruckSize       string            `json:"truck_size"`
	TruckNo         string            `json:"truck_no"`
	LoadDate        string            `json:"load_date"`
	LoadStartTime   string            `json:"load_start_time"`
	LoadEndTime     string            `json:"load_end_time"`
	OrderType       string            `json:"order_type"`
	Origin          string            `json:"origin"`
	Destination     string            `json:"destination"`
	ServiceModa     string            `json:"service_moda"`
	ServiceType     string            `json:"service_type"`
	ChargeUom       string            `json:"charge_uom"`
	Remarks         string            `json:"remarks"`
	Items           []OrderItem       `json:"items"`
}

func (c *ShippingController) GetOutboundList(ctx *fiber.Ctx) error {

	outboundRepo := repositories.NewShippingRepository(c.DB)
	rawOutboundList, err := outboundRepo.GetAllOutboundListAvailableForWorkOrder()
	if err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true,
		"message": "Outbound found",
		"data":    rawOutboundList,
	})
}

func (c *ShippingController) GetOutboundListAvailable(ctx *fiber.Ctx) error {

	outboundRepo := repositories.NewShippingRepository(c.DB)
	rawOutboundList, err := outboundRepo.GetAllOutboundList()
	if err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true,
		"message": "Outbound found",
		"data":    rawOutboundList,
	})
}

func (c *ShippingController) CreateOrder(ctx *fiber.Ctx) error {
	var payload Order

	// =========================================
	// PARSE PAYLOAD
	// =========================================

	if err := ctx.BodyParser(&payload); err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "Invalid payload",
			"error":   err.Error(),
		})
	}

	if len(payload.Items) == 0 {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "At least one DO is required",
		})
	}

	fmt.Println("Create Outbound Payload:", payload)

	userID := int(ctx.Locals("userID").(float64))

	// =========================================
	// BEGIN TRANSACTION
	// =========================================

	tx := c.DB.Begin()

	if tx.Error != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"success": false,
			"message": "Could not start transaction",
			"error":   tx.Error.Error(),
		})
	}

	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
			panic(r)
		}
	}()

	// =========================================
	// GENERATE SPK NUMBER
	// =========================================

	orderNo, err := GenerateOrderNo(tx)

	if err != nil {
		tx.Rollback()

		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"success": false,
			"message": "Failed to generate order no",
			"error":   err.Error(),
		})
	}

	shippingRepo := repositories.NewShippingRepository(tx)

	// =========================================
	// CREATE SPK HEADER
	// =========================================

	now := time.Now()

	var orderHeader models.OrderHeader

	orderHeader.OrderNo = orderNo
	orderHeader.Driver = payload.Driver
	orderHeader.DriverPhone = payload.DriverPhone
	orderHeader.OrderDate = payload.OrderDate
	orderHeader.TransporterCode = payload.TransporterCode
	orderHeader.TransporterName = payload.TransporterName
	orderHeader.TruckNo = payload.TruckNo
	orderHeader.TruckSize = payload.TruckSize
	orderHeader.TruckType = payload.TruckType
	orderHeader.LoadDate = payload.LoadDate
	orderHeader.LoadStartTime = payload.LoadStartTime
	orderHeader.LoadEndTime = payload.LoadEndTime
	orderHeader.OrderType = payload.OrderType
	orderHeader.Origin = strings.ToUpper(strings.TrimSpace(payload.Origin))
	orderHeader.Destination = strings.ToUpper(strings.TrimSpace(payload.Destination))
	orderHeader.ServiceModa = strings.ToUpper(strings.TrimSpace(payload.ServiceModa))
	orderHeader.ServiceType = strings.ToUpper(strings.TrimSpace(payload.ServiceType))
	orderHeader.ChargeUom = strings.ToUpper(strings.TrimSpace(payload.ChargeUom))
	orderHeader.Remarks = payload.Remarks
	orderHeader.CreatedBy = userID
	orderHeader.CreatedAt = now
	orderHeader.UpdatedAt = now

	if err := tx.Create(&orderHeader).Error; err != nil {
		tx.Rollback()

		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"success": false,
			"message": "Failed to insert order header",
			"error":   err.Error(),
		})
	}

	// =========================================
	// CREATE SPK DETAILS + VAS
	// =========================================

	var createdOrderDetails []models.OrderDetail
	seenOutboundIDs := make(map[int64]bool, len(payload.Items))

	for _, item := range payload.Items {
		outboundID := int64(item.OutboundID)
		if outboundID <= 0 || seenOutboundIDs[outboundID] {
			tx.Rollback()
			return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "message": "Each outbound can appear only once in a shipping order"})
		}
		seenOutboundIDs[outboundID] = true
		var outbound models.OutboundHeader
		if err := tx.Where("id = ? AND outbound_no = ?", outboundID, item.OutboundNo).First(&outbound).Error; err != nil {
			tx.Rollback()
			return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "message": "Selected picking order was not found"})
		}
		if !strings.EqualFold(strings.TrimSpace(outbound.Status), "complete") {
			tx.Rollback()
			return ctx.Status(fiber.StatusConflict).JSON(fiber.Map{"success": false, "message": "Only completed picking orders can be added to a shipping order"})
		}
		reservedPackageIDs := tx.Table("surat_jalan_packages").Select("outbound_barcode_id").Where("is_active = ?", true)
		var availablePackageCount int64
		if err := tx.Model(&models.OutboundBarcode{}).Where("outbound_id = ? AND id NOT IN (?)", outboundID, reservedPackageIDs).Count(&availablePackageCount).Error; err != nil {
			tx.Rollback()
			return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to validate available packages", "error": err.Error()})
		}
		if availablePackageCount == 0 {
			tx.Rollback()
			return ctx.Status(fiber.StatusConflict).JSON(fiber.Map{"success": false, "message": "No unreserved packages remain for this picking order. The failed delivery must be confirmed as returned and approved for redelivery before retrying."})
		}

		var orderItem models.OrderDetail

		orderItem.OrderID = orderHeader.ID
		orderItem.OrderNo = orderHeader.OrderNo
		orderItem.OutboundID = item.OutboundID
		orderItem.OutboundNo = item.OutboundNo
		orderItem.ShipmentID = item.ShipmentID
		// Preserve the failed-dispatch lineage when returned goods are scheduled again.
		var previousOrderNo string
		if err := tx.Table("surat_jalan_headers sjh").
			Select("sjh.order_no").
			Joins("JOIN surat_jalan_details sjd ON sjd.sj_id = sjh.id").
			Where("sjd.outbound_id = ? AND sjh.status = ?", fmt.Sprint(item.OutboundID), "RETURNED").
			Order("sjh.returned_at DESC, sjh.id DESC").Limit(1).Scan(&previousOrderNo).Error; err != nil {
			tx.Rollback()
			return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to resolve retry history", "error": err.Error()})
		}
		// Serialize retries for the same DO so two users cannot create competing retry SPKs.
		var lockedOutboundID int64
		if err := tx.Raw("SELECT id FROM outbound_headers WITH (UPDLOCK, HOLDLOCK) WHERE id = ?", outboundID).Scan(&lockedOutboundID).Error; err != nil {
			tx.Rollback()
			return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to lock outbound for shipping assignment", "error": err.Error()})
		}
		var priorOrderDetailCount int64
		if err := tx.Model(&models.OrderDetail{}).Where("outbound_id = ?", item.OutboundID).Count(&priorOrderDetailCount).Error; err != nil {
			tx.Rollback()
			return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to validate prior shipping assignments", "error": err.Error()})
		}
		if priorOrderDetailCount > 0 {
			if previousOrderNo == "" {
				tx.Rollback()
				return ctx.Status(fiber.StatusConflict).JSON(fiber.Map{"success": false, "message": "This DO is already assigned to a shipping order. It can be reassigned only after failed delivery is returned to the warehouse."})
			}
			var retryCount int64
			if err := tx.Model(&models.OrderDetail{}).Where("outbound_id = ? AND retry_of_order_no = ?", item.OutboundID, previousOrderNo).Count(&retryCount).Error; err != nil {
				tx.Rollback()
				return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to validate retry assignment", "error": err.Error()})
			}
			if retryCount > 0 {
				tx.Rollback()
				return ctx.Status(fiber.StatusConflict).JSON(fiber.Map{"success": false, "message": "A retry SPK has already been created for the latest returned delivery"})
			}
		}
		orderItem.RetryOfOrderNo = previousOrderNo
		orderItem.DelivTo = item.DelivTo
		orderItem.DelivToName = item.DelivToName
		orderItem.DelivAddress = item.DelivAddress
		orderItem.DelivCity = item.DelivCity
		orderItem.QtyKoli = item.QtyKoli
		orderItem.VasKoli = item.VasKoli
		orderItem.TotalItem = item.TotalItem
		orderItem.TotalQty = item.TotalQty
		orderItem.TotalCBM = item.TotalCBM
		orderItem.Remarks = item.Remarks
		orderItem.OrderType = item.OrderType

		// Delivery assignment
		if err := applyDeliveryAssignment(tx, item, &orderItem); err != nil {
			tx.Rollback()

			return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"success": false,
				"message": "Invalid delivery assignment",
				"error":   err.Error(),
			})
		}

		orderItem.CreatedBy = userID
		orderItem.CreatedAt = now
		orderItem.UpdatedAt = now

		if err := tx.Create(&orderItem).Error; err != nil {
			tx.Rollback()

			return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"success": false,
				"message": "Failed to insert order item",
				"error":   err.Error(),
			})
		}

		// Simpan detail SPK yang berhasil dibuat.
		createdOrderDetails = append(createdOrderDetails, orderItem)

		// =====================================
		// CALCULATE VAS
		// =====================================

		vasCalculated, err := shippingRepo.CalculatVasOutbound(
			int(item.OutboundID),
		)

		if err != nil {
			tx.Rollback()

			return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"success": false,
				"message": "Failed to calculate outbound VAS",
				"error":   err.Error(),
			})
		}

		if len(vasCalculated) > 0 {

			for _, vasItem := range vasCalculated {

				newOutboundVas := models.OutboundVas{
					OutboundID:   vasItem.OutboundID,
					OutboundNo:   vasItem.OutboundNo,
					OutboundDate: vasItem.OutboundDate,
					QtyItem:      vasItem.QtyItem,
					QtyKoli:      vasItem.VasKoli,
					MainVasName:  vasItem.MainVasName,
					DefaultPrice: vasItem.DefaultPrice,
					IsKoli:       vasItem.IsKoli,
					TotalPrice:   vasItem.TotalPrice,
					CreatedBy:    userID,
					UpdatedBy:    userID,
				}

				if err := tx.Create(&newOutboundVas).Error; err != nil {
					tx.Rollback()

					return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
						"success": false,
						"message": "Failed to insert outbound VAS",
						"error":   err.Error(),
					})
				}
			}
		}
	}

	// =========================================
	// BUILD AUTOMATIC SJ PAYLOAD
	// =========================================

	sjReq := sjPayload{
		Driver:          orderHeader.Driver,
		DriverPhone:     orderHeader.DriverPhone,
		TruckType:       orderHeader.TruckType,
		TruckSize:       orderHeader.TruckSize,
		TruckNo:         orderHeader.TruckNo,
		TransporterCode: orderHeader.TransporterCode,
		TransporterName: orderHeader.TransporterName,
		Remarks:         orderHeader.Remarks,
	}

	// =========================================
	// GET ALL PACKAGES FOR EACH DO
	// =========================================

	for _, detail := range createdOrderDetails {

		var packageIDs []uint64

		err := tx.Model(&models.OutboundBarcode{}).
			Where("outbound_no = ?", detail.OutboundNo).
			Pluck("id", &packageIDs).Error

		if err != nil {
			tx.Rollback()

			return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"success": false,
				"message": "Failed to load outbound packages",
				"error":   err.Error(),
			})
		}

		// SJ wajib memiliki minimal satu package per DO.
		if len(packageIDs) == 0 {
			tx.Rollback()

			return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"success": false,
				"message": "Cannot create SJ because a DO has no packages",
				"error":   fmt.Sprintf("No outbound packages found for DO %s", detail.OutboundNo),
			})
		}

		sjReq.Items = append(sjReq.Items, sjPackageSelection{
			OrderDetailID: sjID(detail.ID),
			OutboundNo:    detail.OutboundNo,
			PackageIDs:    packageIDs,
		})
	}

	// =========================================
	// CREATE SJ USING SAME TRANSACTION
	// =========================================

	sjHeader, err := c.saveSJTx(
		ctx,
		tx,
		orderNo,
		"",
		sjReq,
	)

	if err != nil {
		tx.Rollback()
		return err
	}

	// =========================================
	// COMMIT SPK + VAS + SJ
	// =========================================

	if err := tx.Commit().Error; err != nil {
		tx.Rollback()

		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"success": false,
			"message": "Failed to commit manifest and delivery note transaction",
			"error":   err.Error(),
		})
	}

	// =========================================
	// RESPONSE
	// =========================================

	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true,
		"message": "Manifest and delivery note created successfully",
		"data": fiber.Map{
			"order_no":  orderNo,
			"sj_no":     sjHeader.SJNo,
			"sj_status": sjHeader.Status,
		},
	})
}

// func (c *ShippingController) CreateOrder(ctx *fiber.Ctx) error {
// 	var payload Order

// 	// Parse JSON payload
// 	if err := ctx.BodyParser(&payload); err != nil {
// 		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
// 			"success": false,
// 			"message": "Invalid payload",
// 			"error":   err.Error(),
// 		})
// 	}

// 	fmt.Println("Create Outbound Payload:", payload)

// 	// return nil
// 	// Mulai transaction
// 	tx := c.DB.Begin()
// 	defer func() {
// 		if r := recover(); r != nil {
// 			tx.Rollback()
// 		}
// 	}()

// 	// Generate Order No
// 	orderNo, err := GenerateOrderNo(tx)
// 	if err != nil {
// 		tx.Rollback()
// 		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
// 			"success": false,
// 			"message": "Failed to generate order no",
// 			"error":   err.Error(),
// 		})
// 	}

// 	shippingRepo := repositories.NewShippingRepository(tx)

// 	// Insert To Order Header

// 	var orderHeader models.OrderHeader
// 	orderHeader.OrderNo = orderNo
// 	orderHeader.Driver = payload.Driver
// 	orderHeader.DriverPhone = payload.DriverPhone
// 	orderHeader.OrderDate = payload.OrderDate
// 	orderHeader.TransporterCode = payload.TransporterCode
// 	orderHeader.TransporterName = payload.TransporterName
// 	orderHeader.TruckNo = payload.TruckNo
// 	orderHeader.TruckSize = payload.TruckSize
// 	orderHeader.TruckType = payload.TruckType
// 	orderHeader.LoadDate = payload.LoadDate
// 	orderHeader.LoadStartTime = payload.LoadStartTime
// 	orderHeader.LoadEndTime = payload.LoadEndTime
// 	orderHeader.OrderType = payload.OrderType
// 	orderHeader.Remarks = payload.Remarks
// 	orderHeader.CreatedBy = int(ctx.Locals("userID").(float64))
// 	orderHeader.CreatedAt = time.Now()
// 	orderHeader.UpdatedAt = time.Now()
// 	if err := tx.Create(&orderHeader).Error; err != nil {
// 		tx.Rollback()
// 		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
// 			"success": false,
// 			"message": "Failed to insert order header",
// 			"error":   err.Error(),
// 		})
// 	}

// 	// Insert To Order Items
// 	for _, item := range payload.Items {
// 		var orderItem models.OrderDetail
// 		orderItem.OrderID = orderHeader.ID
// 		orderItem.OrderNo = orderHeader.OrderNo
// 		orderItem.OutboundID = item.OutboundID
// 		orderItem.OutboundNo = item.OutboundNo
// 		orderItem.ShipmentID = item.ShipmentID
// 		orderItem.DelivTo = item.DelivTo
// 		orderItem.DelivToName = item.DelivToName
// 		orderItem.DelivAddress = item.DelivAddress
// 		orderItem.DelivCity = item.DelivCity
// 		orderItem.QtyKoli = item.QtyKoli
// 		orderItem.VasKoli = item.VasKoli
// 		orderItem.TotalItem = item.TotalItem
// 		orderItem.TotalQty = item.TotalQty
// 		orderItem.TotalCBM = item.TotalCBM
// 		orderItem.Remarks = item.Remarks
// 		orderItem.OrderType = item.OrderType

// 		if err := applyDeliveryAssignment(tx, item, &orderItem); err != nil {
// 			tx.Rollback()

// 			return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
// 				"success": false,
// 				"message": "Invalid delivery assignment",
// 				"error":   err.Error(),
// 			})
// 		}

// 		orderItem.CreatedBy = int(ctx.Locals("userID").(float64))
// 		orderItem.CreatedAt = time.Now()
// 		orderItem.UpdatedAt = time.Now()
// 		if err := tx.Debug().Create(&orderItem).Error; err != nil {
// 			tx.Rollback()
// 			return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
// 				"success": false,
// 				"message": "Failed to insert order item",
// 				"error":   err.Error(),
// 			})
// 		}

// 		vasCalculated, err := shippingRepo.CalculatVasOutbound(int(item.OutboundID))
// 		if err != nil {
// 			tx.Rollback()
// 			return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
// 		}
// 		if len(vasCalculated) > 0 {
// 			for _, vas_item := range vasCalculated {
// 				newOutboundVas := models.OutboundVas{
// 					OutboundID:   vas_item.OutboundID,
// 					OutboundNo:   vas_item.OutboundNo,
// 					OutboundDate: vas_item.OutboundDate,
// 					QtyItem:      vas_item.QtyItem,
// 					QtyKoli:      vas_item.VasKoli,
// 					MainVasName:  vas_item.MainVasName,
// 					DefaultPrice: vas_item.DefaultPrice,
// 					IsKoli:       vas_item.IsKoli,
// 					TotalPrice:   vas_item.TotalPrice,
// 					CreatedBy:    int(ctx.Locals("userID").(float64)),
// 					UpdatedBy:    int(ctx.Locals("userID").(float64)),
// 				}

// 				if err := tx.Debug().Create(&newOutboundVas).Error; err != nil {
// 					tx.Rollback()
// 					return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
// 				}
// 			}
// 		}
// 	}

// 	// Commit
// 	if err := tx.Commit().Error; err != nil {
// 		tx.Rollback()
// 		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
// 			"success": false,
// 			"message": "Failed to commit transaction",
// 			"error":   err.Error(),
// 		})
// 	}

// 	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
// 		"success": true,
// 		"message": "Work order created successfully",
// 		"data": fiber.Map{
// 			"order_no": orderNo,
// 		},
// 	})
// }

func (c *ShippingController) GetListOrder(ctx *fiber.Ctx) error {
	orderRepo := repositories.NewShippingRepository(c.DB)
	orderList, err := orderRepo.GetOrderSummaryList()
	if err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{"success": true, "message": "Order found", "data": orderList})
}

func (c *ShippingController) GetOrderByNo(ctx *fiber.Ctx) error {
	order_no := ctx.Params("order_no")
	var OrderHeader models.OrderHeader
	if err := c.DB.Debug().
		Preload("Items").
		First(&OrderHeader, "order_no = ?", order_no).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ctx.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Order not found"})
		}
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{"success": true, "data": OrderHeader, "message": "Order found"})
}

func (c *ShippingController) GetOrderAndDetailByNo(ctx *fiber.Ctx) error {
	orderNo := ctx.Params("order_no")

	var orderHeader models.OrderHeader

	if err := c.DB.Debug().
		Preload("Items").
		First(&orderHeader, "order_no = ?", orderNo).Error; err != nil {

		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ctx.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"success": false,
				"error":   "Order not found",
			})
		}

		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"success": false,
			"error":   err.Error(),
		})
	}

	shippingRepo := repositories.NewShippingRepository(c.DB)

	orderDetailItems, err := shippingRepo.GetOrderDetailItem(int(orderHeader.ID))
	if err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"success": false,
			"error":   err.Error(),
		})
	}

	// Map Delivery Hub assignment by Outbound ID.
	type DeliveryAssignment struct {
		DeliveryMode       string
		DeliveryHubID      *uint
		DeliveryHubCode    string
		DeliveryHubName    string
		DeliveryHubAddress string
		DeliveryHubCity    string
	}

	// assignmentMap := make(map[string]DeliveryAssignment)

	assignmentMap := make(map[int64]DeliveryAssignment)

	for _, item := range orderHeader.Items {
		assignmentMap[int64(item.OutboundID)] = DeliveryAssignment{
			DeliveryMode:       item.DeliveryMode,
			DeliveryHubID:      item.DeliveryHubID,
			DeliveryHubCode:    item.DeliveryHubCode,
			DeliveryHubName:    item.DeliveryHubName,
			DeliveryHubAddress: item.DeliveryHubAddress,
			DeliveryHubCity:    item.DeliveryHubCity,
		}
	}

	for i := range orderDetailItems {
		outboundID := int64(orderDetailItems[i].OutboundID)
		if assignment, exists := assignmentMap[outboundID]; exists {
			orderDetailItems[i].DeliveryMode = assignment.DeliveryMode
			orderDetailItems[i].DeliveryHubID = assignment.DeliveryHubID
			orderDetailItems[i].DeliveryHubCode = assignment.DeliveryHubCode
			orderDetailItems[i].DeliveryHubName = assignment.DeliveryHubName
			orderDetailItems[i].DeliveryHubAddress = assignment.DeliveryHubAddress
			orderDetailItems[i].DeliveryHubCity = assignment.DeliveryHubCity
		} else {
			orderDetailItems[i].DeliveryMode = "DIRECT"
		}
	}

	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true,
		"data": fiber.Map{
			"order":        orderHeader,
			"detail_items": orderDetailItems,
		},
		"message": "Order found",
	})
}

func (c *ShippingController) UpdateOrderByID(ctx *fiber.Ctx) error {
	order_no := ctx.Params("order_no")

	var payload Order

	if err := ctx.BodyParser(&payload); err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	// Mulai transaction
	tx := c.DB.Begin()
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	userID := int(ctx.Locals("userID").(float64))
	var orderHeader models.OrderHeader
	if err := tx.Debug().First(&orderHeader, "order_no = ?", order_no).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			tx.Rollback()
			return ctx.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Order not found"})
		}
		tx.Rollback()
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	if strings.EqualFold(strings.TrimSpace(orderHeader.Status), "loaded") {
		tx.Rollback()
		return ctx.Status(fiber.StatusConflict).JSON(fiber.Map{
			"success": false,
			"message": "Loaded shipping orders cannot be edited. Reopen the order first if changes are required.",
		})
	}
	orderHeader.Driver = payload.Driver
	orderHeader.DriverPhone = payload.DriverPhone
	orderHeader.OrderDate = payload.OrderDate
	orderHeader.TransporterCode = payload.TransporterCode
	orderHeader.TransporterName = payload.TransporterName
	orderHeader.TruckSize = payload.TruckSize
	orderHeader.TruckNo = payload.TruckNo
	orderHeader.TruckType = payload.TruckType
	orderHeader.LoadDate = payload.LoadDate
	orderHeader.LoadStartTime = payload.LoadStartTime
	orderHeader.LoadEndTime = payload.LoadEndTime
	orderHeader.OrderType = payload.OrderType
	orderHeader.Origin = strings.ToUpper(strings.TrimSpace(payload.Origin))
	orderHeader.Destination = strings.ToUpper(strings.TrimSpace(payload.Destination))
	orderHeader.ServiceModa = strings.ToUpper(strings.TrimSpace(payload.ServiceModa))
	orderHeader.ServiceType = strings.ToUpper(strings.TrimSpace(payload.ServiceType))
	orderHeader.ChargeUom = strings.ToUpper(strings.TrimSpace(payload.ChargeUom))
	orderHeader.Remarks = payload.Remarks
	orderHeader.CreatedBy = userID
	orderHeader.CreatedAt = time.Now()
	orderHeader.UpdatedAt = time.Now()

	if err := tx.Model(&models.OrderHeader{}).Where("id = ?", orderHeader.ID).Updates(orderHeader).Error; err != nil {
		tx.Rollback()
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	// Use a map for these fields so GORM writes the submitted strings explicitly,
	// including intentional empty values when a user clears a selection.
	if err := tx.Model(&models.OrderHeader{}).Where("id = ?", orderHeader.ID).Updates(map[string]interface{}{
		"origin": orderHeader.Origin, "destination": orderHeader.Destination,
		"service_moda": orderHeader.ServiceModa, "service_type": orderHeader.ServiceType,
		"charge_uom": orderHeader.ChargeUom,
	}).Error; err != nil {
		tx.Rollback()
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	if len(payload.Items) < 1 {
		tx.Rollback()
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "No items found",
			"error":   "No items found",
		})
	}

	// update outbound detail
	for _, item := range payload.Items {

		var orderItem models.OrderDetail

		// Coba cari berdasarkan ID
		err := tx.Debug().First(&orderItem, "id = ?", item.ID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {

			newItem := models.OrderDetail{
				OrderID:      orderHeader.ID,
				OrderNo:      orderHeader.OrderNo,
				OutboundID:   item.OutboundID,
				OutboundNo:   item.OutboundNo,
				ShipmentID:   item.ShipmentID,
				DelivTo:      item.DelivTo,
				DelivToName:  item.DelivToName,
				DelivAddress: item.DelivAddress,
				DelivCity:    item.DelivCity,
				QtyKoli:      item.QtyKoli,
				VasKoli:      item.VasKoli,
				TotalItem:    item.TotalItem,
				TotalQty:     item.TotalQty,
				TotalCBM:     item.TotalCBM,
				OrderType:    item.OrderType,
				CreatedBy:    userID,
			}

			if err := applyDeliveryAssignment(tx, item, &newItem); err != nil {
				tx.Rollback()

				return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
					"success": false,
					"message": "Invalid delivery assignment",
					"error":   err.Error(),
				})
			}

			if err := tx.Create(&newItem).Error; err != nil {
				tx.Rollback()
				return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
			}

		} else if err == nil {
			orderItem.OrderID = orderHeader.ID
			orderItem.OrderNo = orderHeader.OrderNo
			orderItem.OutboundID = item.OutboundID
			orderItem.OutboundNo = item.OutboundNo
			orderItem.ShipmentID = item.ShipmentID
			orderItem.DelivTo = item.DelivTo
			orderItem.DelivToName = item.DelivToName
			orderItem.DelivAddress = item.DelivAddress
			orderItem.DelivCity = item.DelivCity
			orderItem.QtyKoli = item.QtyKoli
			orderItem.VasKoli = item.VasKoli
			orderItem.TotalItem = item.TotalItem
			orderItem.TotalQty = item.TotalQty
			orderItem.TotalCBM = item.TotalCBM
			orderItem.Remarks = item.Remarks
			orderItem.OrderType = item.OrderType

			orderItem.CreatedBy = int(ctx.Locals("userID").(float64))
			orderItem.CreatedAt = time.Now()
			orderItem.UpdatedAt = time.Now()

			if err := applyDeliveryAssignment(tx, item, &orderItem); err != nil {
				tx.Rollback()

				return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
					"success": false,
					"message": "Invalid delivery assignment",
					"error":   err.Error(),
				})
			}

			if err := tx.Save(&orderItem).Error; err != nil {
				tx.Rollback()
				return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
			}
		} else {
			tx.Rollback()
			return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
		}
	}

	orderDetailNewest := []models.OrderDetail{}
	if err := tx.Debug().Where("order_no = ?", order_no).Order("created_at desc").Find(&orderDetailNewest).Error; err != nil {
		tx.Rollback()
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	shippingRepo := repositories.NewShippingRepository(tx)

	if len(orderDetailNewest) > 0 {
		for _, item := range orderDetailNewest {

			// Delete Outbound Vas existing
			if err := tx.Where("outbound_id = ?", item.OutboundID).Unscoped().Delete(&models.OutboundVas{}).Error; err != nil {
				tx.Rollback()
				return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
			}

			vasCalculated, err := shippingRepo.CalculatVasOutbound(int(item.OutboundID))
			if err != nil {
				tx.Rollback()
				return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
			}
			if len(vasCalculated) > 0 {
				for _, vas_item := range vasCalculated {
					newOutboundVas := models.OutboundVas{
						OutboundID:   vas_item.OutboundID,
						OutboundNo:   vas_item.OutboundNo,
						OutboundDate: vas_item.OutboundDate,
						QtyItem:      vas_item.QtyItem,
						QtyKoli:      vas_item.VasKoli,
						MainVasName:  vas_item.MainVasName,
						DefaultPrice: vas_item.DefaultPrice,
						IsKoli:       vas_item.IsKoli,
						TotalPrice:   vas_item.TotalPrice,
						CreatedBy:    int(ctx.Locals("userID").(float64)),
						UpdatedBy:    int(ctx.Locals("userID").(float64)),
					}

					if err := tx.Debug().Create(&newOutboundVas).Error; err != nil {
						tx.Rollback()
						return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
					}
				}
			}
		}
	}

	// Commit
	if err := tx.Commit().Error; err != nil {
		tx.Rollback()
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"success": false,
			"message": "Failed to commit transaction",
			"error":   err.Error(),
		})
	}

	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{"success": true, "message": "Manifest updated successfully", "data": orderHeader})
}

func (c *ShippingController) DeleteItemOrderByID(ctx *fiber.Ctx) error {
	id := ctx.Params("id")
	tx := c.DB.Begin()
	if tx.Error != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Could not start transaction", "error": tx.Error.Error()})
	}
	var item models.OrderDetail
	if err := tx.First(&item, "id = ?", id).Error; err != nil {
		tx.Rollback()
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ctx.Status(fiber.StatusNotFound).JSON(fiber.Map{"success": false, "message": "Order item not found"})
		}
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to load order item", "error": err.Error()})
	}
	var orderHeader models.OrderHeader
	if err := tx.Select("id", "status").First(&orderHeader, "id = ?", item.OrderID).Error; err != nil {
		tx.Rollback()
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to load shipping order", "error": err.Error()})
	}
	if strings.EqualFold(strings.TrimSpace(orderHeader.Status), "loaded") {
		tx.Rollback()
		return ctx.Status(fiber.StatusConflict).JSON(fiber.Map{
			"success": false,
			"message": "Items in a loaded shipping order cannot be edited.",
		})
	}
	if err := tx.Unscoped().Delete(&item).Error; err != nil {
		tx.Rollback()
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to delete order item", "error": err.Error()})
	}
	if err := tx.Commit().Error; err != nil {
		tx.Rollback()
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to commit item deletion", "error": err.Error()})
	}
	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{"success": true, "message": "Delete Order successfully"})
}
func (c *ShippingController) UpdateOrderStatus(ctx *fiber.Ctx) error {
	type StatusPayload struct {
		OrderNos []string `json:"order_nos"` // bisa satu atau banyak
		Status   string   `json:"status"`    // "loaded", "open", dst
	}

	var payload StatusPayload
	if err := ctx.BodyParser(&payload); err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "Invalid payload",
			"error":   err.Error(),
		})
	}

	if len(payload.OrderNos) == 0 {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "No order numbers provided",
		})
	}

	allowedStatuses := map[string]bool{
		"open":   true,
		"loaded": true,
	}
	if !allowedStatuses[payload.Status] {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "Invalid status. Allowed: open, loaded",
		})
	}

	userID := int(ctx.Locals("userID").(float64))

	if payload.Status == "loaded" {
		if !config.TMSExternalJobsEnabled {
			var openOrders []models.OrderHeader
			if err := c.DB.Select("id", "order_no").Where("order_no IN ? AND status = ?", payload.OrderNos, "open").Find(&openOrders).Error; err != nil {
				return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
					"success": false, "message": "Failed to load open shipping orders", "error": err.Error(),
				})
			}
			result := c.DB.Model(&models.OrderHeader{}).
				Where("order_no IN ? AND status = ?", payload.OrderNos, "open").
				Updates(map[string]interface{}{
					"status": "loaded", "updated_by": userID, "updated_at": time.Now(),
				})
			if result.Error != nil {
				return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
					"success": false, "message": "Failed to update status", "error": result.Error.Error(),
				})
			}
			for _, order := range openOrders {
				orderNo := order.OrderNo
				go integration_service.Dispatch(c.DB, c.QueryDB, "order.loaded", map[string]interface{}{
					"order_no": orderNo, "status": "loaded", "updated_by": userID,
				})
			}
			return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
				"success":       true,
				"message":       fmt.Sprintf("%d order(s) updated to 'loaded' (TMS integration disabled)", result.RowsAffected),
				"rows_affected": result.RowsAffected,
			})
		}

		// Push only on a real open -> loaded transition. Keep the WMS order open
		// when TMS rejects the payload so the user can correct data and retry.
		var transitioned []string
		pushErrors := make(map[string]string)
		seen := make(map[string]bool)
		for _, orderNo := range payload.OrderNos {
			orderNo = strings.TrimSpace(orderNo)
			if orderNo == "" || seen[orderNo] {
				continue
			}
			seen[orderNo] = true

			var current models.OrderHeader
			err := c.DB.Select("id", "order_no", "status").Where("order_no = ?", orderNo).First(&current).Error
			if err != nil {
				pushErrors[orderNo] = "Shipping order not found: " + err.Error()
				continue
			}
			if !strings.EqualFold(current.Status, "open") {
				continue
			}

			if err := tms_service.PushShippingOrderToTMS(c.DB, orderNo); err != nil {
				pushErrors[orderNo] = err.Error()
				continue
			}
			result := c.DB.Model(&models.OrderHeader{}).
				Where("order_no = ? AND status = ?", orderNo, "open").
				Updates(map[string]interface{}{
					"status": "loaded", "updated_by": userID, "updated_at": time.Now(),
				})
			if result.Error != nil {
				pushErrors[orderNo] = "TMS accepted the job but WMS status update failed: " + result.Error.Error()
				continue
			}
			if result.RowsAffected > 0 {
				transitioned = append(transitioned, orderNo)
			}
		}

		for _, orderNo := range transitioned {
			orderNo := orderNo
			go integration_service.Dispatch(c.DB, c.QueryDB, "order.loaded", map[string]interface{}{
				"order_no": orderNo, "status": "loaded", "updated_by": userID,
			})
		}

		if len(pushErrors) > 0 {
			return ctx.Status(fiber.StatusBadGateway).JSON(fiber.Map{
				"success":       false,
				"message":       "Some shipping orders were not pushed to TMS and remain open.",
				"rows_affected": len(transitioned),
				"tms_errors":    pushErrors,
			})
		}
		return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
			"success":       true,
			"message":       fmt.Sprintf("%d order(s) pushed to TMS and updated to 'loaded'", len(transitioned)),
			"rows_affected": len(transitioned),
		})
	}

	result := c.DB.Model(&models.OrderHeader{}).
		Where("order_no IN ?", payload.OrderNos).
		Updates(map[string]interface{}{
			"status": payload.Status, "updated_by": userID, "updated_at": time.Now(),
		})
	if result.Error != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"success": false, "message": "Failed to update status", "error": result.Error.Error(),
		})
	}
	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
		"success":       true,
		"message":       fmt.Sprintf("%d order(s) updated to '%s'", result.RowsAffected, payload.Status),
		"rows_affected": result.RowsAffected,
	})
}

// OrderSummaryFilterRow — struct hasil query ringkasan order untuk list page.
// Sesuaikan field dengan kolom aktual di tabel order_headers dan order_details.
type OrderSummaryFilterRow struct {
	ID              interface{} `json:"ID"`
	OrderNo         string      `json:"order_no"`
	OrderDate       string      `json:"order_date"`
	Status          string      `json:"status"`
	Driver          string      `json:"driver"`
	TransporterCode string      `json:"transporter_code"`
	TransporterName string      `json:"transporter_name"`
	TruckType       string      `json:"truck_type"`
	TruckSize       string      `json:"truck_size"`
	TruckNo         string      `json:"truck_no"`
	LoadDate        string      `json:"load_date"`
	OrderType       string      `json:"order_type"`
	Remarks         string      `json:"remarks"`
	TotalDO         int         `json:"total_do"`   // COUNT(DISTINCT order_details.id)
	TotalDrop       int         `json:"total_drop"` // COUNT(DISTINCT deliv_to)
	TotalKoli       int         `json:"total_koli"`
	TotalItem       int         `json:"total_item"`
	TotalQty        int         `json:"total_qty"`
	TotalCBM        float64     `json:"total_cbm"`
}

func (c *ShippingController) GetListOrderFilter(ctx *fiber.Ctx) error {
	// ── 1. Parse query params ─────────────────────────────────────────────────

	const layout = "2006-01-02"
	now := time.Now()

	// Default: 7 hari ke belakang
	startDate := now.AddDate(0, 0, -7).Format(layout)
	endDate := now.Format(layout)

	if v := ctx.Query("start_date"); v != "" {
		startDate = v
	}
	if v := ctx.Query("end_date"); v != "" {
		endDate = v
	}

	search := strings.TrimSpace(ctx.Query("search"))      // order header fields
	searchDO := strings.TrimSpace(ctx.Query("search_do")) // DO No di dalam items

	// statuses: "open,loaded" → ["open","loaded"]
	var statusList []string
	if v := ctx.Query("statuses"); v != "" {
		for _, s := range strings.Split(v, ",") {
			if t := strings.TrimSpace(s); t != "" {
				statusList = append(statusList, t)
			}
		}
	}

	// ── 2. Build query ────────────────────────────────────────────────────────
	//
	// Kita query langsung ke DB pakai raw GORM builder agar fleksibel.
	// order_headers  → oh
	// order_details  → od
	//
	// Jika search_do aktif: filter ke order yang punya setidaknya 1 baris
	// di order_details dengan shipment_id LIKE '%search_do%'.

	db := c.DB

	// SELECT clause — aggregasi dari order_details
	query := db.Table("order_headers oh").
		Select(`
			oh.id                  AS id,
			oh.order_no            AS order_no,
			oh.order_date          AS order_date,
			oh.status              AS status,
			oh.driver              AS driver,
			oh.transporter_code    AS transporter_code,
			oh.transporter_name    AS transporter_name,
			oh.truck_type          AS truck_type,
			oh.truck_size          AS truck_size,
			oh.truck_no            AS truck_no,
			oh.load_date           AS load_date,
			oh.order_type          AS order_type,
			oh.remarks             AS remarks,
			COUNT(DISTINCT od.id)        AS total_do,
			COUNT(DISTINCT od.deliv_to)  AS total_drop,
			COALESCE(SUM(od.qty_koli),  0) AS total_koli,
			COALESCE(SUM(od.total_item),0) AS total_item,
			COALESCE(SUM(od.total_qty), 0) AS total_qty,
			COALESCE(SUM(od.total_cbm), 0) AS total_cbm
		`).
		Joins("LEFT JOIN order_details od ON od.order_id = oh.id AND od.deleted_at IS NULL").
		Where("oh.deleted_at IS NULL").
		// Date range — filter by order_date (cast ke DATE agar jam tidak pengaruh)
		Where("CAST(oh.order_date AS DATE) BETWEEN ? AND ?", startDate, endDate).
		Group("oh.id, oh.order_no, oh.order_date, oh.status, oh.driver, oh.transporter_code, oh.transporter_name, oh.truck_type, oh.truck_size, oh.truck_no, oh.load_date, oh.order_type, oh.remarks").
		Order("oh.order_date DESC, oh.id DESC")

	// Filter status (multi)
	if len(statusList) > 0 {
		query = query.Where("oh.status IN ?", statusList)
	}

	// Filter search header (order_no, transporter, truck_no, driver)
	if search != "" {
		like := "%" + search + "%"
		query = query.Where(
			"oh.order_no LIKE ? OR oh.transporter_name LIKE ? OR oh.truck_no LIKE ? OR oh.driver LIKE ?",
			like, like, like, like,
		)
	}

	// ── Filter search_do ──────────────────────────────────────────────────────
	// Gunakan EXISTS subquery agar tidak menggandakan baris & tetap bisa
	// GROUP BY dengan benar.
	// shipment_id di order_details = DO No.
	if searchDO != "" {
		like := "%" + searchDO + "%"
		query = query.Where(
			`EXISTS (
				SELECT 1
				FROM order_details od2
				WHERE od2.order_id    = oh.id
				  AND od2.deleted_at  IS NULL
				  AND od2.shipment_id LIKE ?
			)`,
			like,
		)
	}

	// ── 3. Execute ────────────────────────────────────────────────────────────

	var results []OrderSummaryFilterRow
	if err := query.Scan(&results).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"success": false,
			"message": "Failed to fetch orders",
			"error":   err.Error(),
		})
	}

	// Kembalikan slice kosong bukan null agar frontend tidak perlu nil-check
	if results == nil {
		results = []OrderSummaryFilterRow{}
	}

	// Tambahkan no urut (sama seperti endpoint lama)
	type OrderSummaryWithNo struct {
		OrderSummaryFilterRow
		No int `json:"no"`
	}
	withNo := make([]OrderSummaryWithNo, len(results))
	for i, r := range results {
		withNo[i] = OrderSummaryWithNo{OrderSummaryFilterRow: r, No: i + 1}
	}

	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true,
		"message": "Orders found",
		"data":    withNo,
	})
}

// Surat jalan

type SuratJalanItem struct {
	ItemID   int     `json:"item_id"`
	ItemCode string  `json:"item_code"`
	ItemName string  `json:"item_name"`
	CTNTotal int     `json:"ctn_total"`
	QtyPack  float64 `json:"qty_pack"`
	Uom      string  `json:"uom"`
	QtyPCS   float64 `json:"qty_pcs"`
	Remarks  string  `json:"remarks"`
}

type SuratJalan struct {
	ShipmentID string `json:"shipment_id"`
	OutboundNo string `json:"outbound_no"`

	DeliveryTo      string `json:"delivery_to"`
	DeliveryToName  string `json:"delivery_to_name"`
	DeliveryAddress string `json:"delivery_address"`
	DeliveryCity    string `json:"delivery_city"`

	TotalCTN     int     `json:"total_ctn"`
	TotalQtyPack float64 `json:"total_qty_pack"`
	TotalQtyPCS  float64 `json:"total_qty_pcs"`
	TotalItem    int     `json:"total_item"`

	Items []SuratJalanItem `json:"items"`
}

type SuratJalanResponse struct {
	OrderNo      string `json:"order_no"`
	OrderDate    string `json:"order_date"`
	LoadDate     string `json:"load_date"`
	DeliveryDate string `json:"delivery_date"`

	OrderType       string `json:"order_type"`
	Driver          string `json:"driver"`
	DriverPhone     string `json:"driver_phone"`
	TruckType       string `json:"truck_type"`
	TruckSize       string `json:"truck_size"`
	TruckNo         string `json:"truck_no"`
	TransporterCode string `json:"transporter_code"`
	TransporterName string `json:"transporter_name"`

	Status  string `json:"status"`
	Remarks string `json:"remarks"`

	TotalShipment int          `json:"total_shipment"`
	Shipments     []SuratJalan `json:"shipments"`
}

// GetSuratJalanByOrderNo retrieves all delivery notes
// associated with a single shipping order (SPK).
func (c *ShippingController) GetSuratJalanByOrderNo(ctx *fiber.Ctx) error {

	orderNo := strings.TrimSpace(ctx.Params("order_no"))

	if orderNo == "" {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "Order number is required",
		})
	}

	// ============================================================
	// 1. GET ORDER HEADER
	// ============================================================

	var order models.OrderHeader

	if err := c.DB.
		Where("order_no = ?", orderNo).
		First(&order).Error; err != nil {

		return ctx.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"success": false,
			"message": "Shipping order not found",
		})
	}

	// ============================================================
	// 2. GET ORDER DETAILS / SHIPMENTS
	// ============================================================

	var orderDetails []models.OrderDetail

	if err := c.DB.
		Where("order_id = ?", order.ID).
		Order("id ASC").
		Find(&orderDetails).Error; err != nil {

		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"success": false,
			"message": "Failed to retrieve shipment details",
			"error":   err.Error(),
		})
	}

	// ============================================================
	// 3. PREPARE RESPONSE HEADER
	// ============================================================

	response := SuratJalanResponse{
		OrderNo:         order.OrderNo,
		OrderDate:       order.OrderDate,
		LoadDate:        order.LoadDate,
		DeliveryDate:    order.DeliveryDate,
		OrderType:       order.OrderType,
		Driver:          order.Driver,
		DriverPhone:     order.DriverPhone,
		TruckType:       order.TruckType,
		TruckSize:       order.TruckSize,
		TruckNo:         order.TruckNo,
		TransporterCode: order.TransporterCode,
		TransporterName: order.TransporterName,
		Status:          order.Status,
		Remarks:         order.Remarks,
		TotalShipment:   len(orderDetails),
		Shipments:       make([]SuratJalan, 0),
	}

	// ============================================================
	// 4. GET EACH SHIPMENT PACKING DETAILS
	// ============================================================

	for _, detail := range orderDetails {

		shipment := SuratJalan{
			ShipmentID: detail.ShipmentID,
			OutboundNo: detail.OutboundNo,

			DeliveryTo:      detail.DelivTo,
			DeliveryToName:  detail.DelivToName,
			DeliveryAddress: detail.DelivAddress,
			DeliveryCity:    detail.DelivCity,

			Items: make([]SuratJalanItem, 0),
		}

		// --------------------------------------------------------
		// Get customer master as fallback
		// --------------------------------------------------------

		if detail.DelivTo != "" {

			var customer models.Customer

			err := c.DB.
				Where("customer_code = ?", detail.DelivTo).
				First(&customer).Error

			if err == nil {

				if shipment.DeliveryToName == "" {
					shipment.DeliveryToName = customer.CustomerName
				}

				if shipment.DeliveryAddress == "" {
					shipment.DeliveryAddress = strings.TrimSpace(
						customer.CustAddr1 + " " + customer.CustAddr2,
					)
				}

				if shipment.DeliveryCity == "" {
					shipment.DeliveryCity = customer.CustCity
				}
			}
		}

		// --------------------------------------------------------
		// Get packed barcode records
		//
		// Important:
		// Use OutboundNo instead of OutboundID because
		// the two models have different ID types.
		// --------------------------------------------------------

		var barcodes []models.OutboundBarcode

		if err := c.DB.
			Preload("Product").
			Where("outbound_no = ?", detail.OutboundNo).
			Find(&barcodes).Error; err != nil {

			return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"success": false,
				"message": "Failed to retrieve outbound packing details",
				"error":   err.Error(),
			})
		}

		// --------------------------------------------------------
		// Aggregate packing by ItemCode + UOM
		// --------------------------------------------------------

		itemMap := make(map[string]*SuratJalanItem)

		// Track unique carton per item
		cartonMap := make(map[string]map[string]bool)

		for _, barcode := range barcodes {

			itemCode := strings.TrimSpace(barcode.ItemCode)
			uom := strings.TrimSpace(barcode.Uom)

			if itemCode == "" {
				continue
			}

			key := itemCode + "|" + strings.ToUpper(uom)

			item, exists := itemMap[key]

			if !exists {

				item = &SuratJalanItem{
					ItemID:   barcode.ItemID,
					ItemCode: itemCode,
					ItemName: barcode.Product.ItemName,
					Uom:      uom,
				}

				itemMap[key] = item
				cartonMap[key] = make(map[string]bool)
			}

			// ----------------------------------------------------
			// Accumulate quantity
			// ----------------------------------------------------

			item.QtyPack += barcode.Quantity

			conversion := getPCSConversion(
				barcode.Product,
				uom,
			)

			item.QtyPCS += barcode.Quantity * conversion

			// ----------------------------------------------------
			// Count unique cartons
			// ----------------------------------------------------

			cartonKey := ""

			if barcode.CartonCode != "" {
				cartonKey = strings.TrimSpace(barcode.CartonCode)

			} else if barcode.CartonID > 0 {
				cartonKey = strings.TrimSpace(
					strings.TrimSpace(
						// CartonID is converted below.
						// No external dependency required.
						strings.TrimSpace(
							uintToString(barcode.CartonID),
						),
					),
				)

			} else if barcode.PackCtnNo != "" &&
				barcode.PackCtnNo != "0" {

				cartonKey = strings.TrimSpace(barcode.PackCtnNo)
			}

			if cartonKey != "" {
				cartonMap[key][cartonKey] = true
			}
		}

		// ========================================================
		// 5. BUILD SHIPMENT ITEM LIST
		// ========================================================

		for key, item := range itemMap {

			item.CTNTotal = len(cartonMap[key])

			shipment.Items = append(shipment.Items, *item)

			shipment.TotalQtyPack += item.QtyPack
			shipment.TotalQtyPCS += item.QtyPCS
			shipment.TotalCTN += item.CTNTotal
		}

		sort.Slice(shipment.Items, func(i, j int) bool {
			return shipment.Items[i].ItemCode <
				shipment.Items[j].ItemCode
		})

		shipment.TotalItem = len(shipment.Items)

		response.Shipments = append(
			response.Shipments,
			shipment,
		)
	}

	// ============================================================
	// 6. RETURN RESPONSE
	// ============================================================

	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true,
		"message": "Delivery notes retrieved successfully",
		"data":    response,
	})
}

func getPCSConversion(product models.Product, uom string) float64 {

	uom = strings.ToUpper(strings.TrimSpace(uom))

	switch uom {

	case "PCS", "PC", "PCE", "EA":
		return 1

	case "DOZ", "DZ", "DOZEN":
		if product.PcsPerDozen > 0 {
			return float64(product.PcsPerDozen)
		}
		return 12

	case "BOX":
		if product.PcsPeBox > 0 {
			return float64(product.PcsPeBox)
		}

	case "SET":
		if product.PcsPerSet > 0 {
			return float64(product.PcsPerSet)
		}

	case "PACK":
		if product.PcsPerPack > 0 {
			return float64(product.PcsPerPack)
		}

	case "CASE", "CTN", "CARTON":
		if product.PcsPerCase > 0 {
			return float64(product.PcsPerCase)
		}

		if product.QtyPerCarton > 0 {
			return float64(product.QtyPerCarton)
		}

	case "GROSS":
		if product.PcsPerGross > 0 {
			return float64(product.PcsPerGross)
		}
	}

	// Unknown UOM: retain the original quantity.
	return 1
}

func uintToString(value uint) string {
	return strconv.FormatUint(uint64(value), 10)
}
