package services

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"fiber-app/config"
	"fiber-app/models"
	"gorm.io/gorm"
)

type tmsExternalJobRequest struct {
	Job    tmsJobHeader  `json:"job"`
	Orders []tmsJobOrder `json:"orders"`
}

type tmsJobHeader struct {
	CustomerGroup  string    `json:"customerGroup"`
	VendorPlan     string    `json:"vendorPlan"`
	VendorActual   string    `json:"vendorActual"`
	PickupDate     time.Time `json:"pickupDate"`
	DeliveryDate   time.Time `json:"deliveryDate"`
	Origin         string    `json:"origin"`
	Destination    string    `json:"destination"`
	TruckSize      string    `json:"truckSize"`
	ServiceModa    string    `json:"serviceModa"`
	ServiceType    string    `json:"serviceType"`
	ChargeUom      string    `json:"chargeUom"`
	TruckId        string    `json:"truckId"`
	DriverName     string    `json:"driverName"`
	MultiDrop      bool      `json:"multiDrop"`
	MultiTrip      bool      `json:"multiTrip"`
	RitaseSequence int       `json:"ritaseSequence"`
	JobType        string    `json:"jobType"`
}

type tmsJobOrder struct {
	CustomerGroup string       `json:"customerGroup"`
	WarehouseCode string       `json:"warehouseCode"`
	InvoiceNo     string       `json:"invoiceNo"`
	ConsigneeCode string       `json:"consigneeCode"`
	Origin        string       `json:"origin"`
	Destination   string       `json:"destination"`
	TruckSize     string       `json:"truckSize"`
	ServiceModa   string       `json:"serviceModa"`
	ServiceType   string       `json:"serviceType"`
	ChargeUom     string       `json:"chargeUom"`
	TotalPackages float64      `json:"totalPackages"`
	DropSequence  int          `json:"dropSequence"`
	Items         []tmsJobItem `json:"items"`
}

type tmsJobItem struct {
	Name            string  `json:"name"`
	Category        string  `json:"category"`
	Unit            string  `json:"unit"`
	Length          int     `json:"length,omitempty"`
	Width           int     `json:"width,omitempty"`
	Height          int     `json:"height,omitempty"`
	Weight          float64 `json:"weight,omitempty"`
	Quantity        int     `json:"quantity"`
	UnitQuantity    int     `json:"unitQuantity"`
	PackageQuantity int     `json:"packageQuantity"`
	Address         string  `json:"address,omitempty"`
}

// PushShippingOrderToTMS maps one WMS SPK and its DOs to the tested TMS API contract.
// Route and service values come from the SPK header masters.
func PushShippingOrderToTMS(db *gorm.DB, orderNo string) error {
	if strings.TrimSpace(config.TMSExternalJobsURL) == "" {
		return fmt.Errorf("TMS_EXTERNAL_JOBS_URL is not configured")
	}
	if strings.TrimSpace(config.TMSExternalJobsAPIKey) == "" {
		return fmt.Errorf("TMS_EXTERNAL_JOBS_API_KEY is not configured")
	}

	var header models.OrderHeader
	if err := db.Where("order_no = ?", orderNo).First(&header).Error; err != nil {
		return fmt.Errorf("load shipping order %s: %w", orderNo, err)
	}

	var details []models.OrderDetail
	if err := db.Where("order_id = ?", header.ID).Order("id ASC").Find(&details).Error; err != nil {
		return fmt.Errorf("load shipping order details: %w", err)
	}
	if len(details) == 0 {
		return fmt.Errorf("shipping order %s has no DO details", orderNo)
	}

	pickup := parseTMSDate(header.LoadDate, header.OrderDate, time.Now())
	delivery := parseTMSDate(header.DeliveryDate, "", pickup.Add(24*time.Hour))
	if !delivery.After(pickup) {
		delivery = pickup.Add(24 * time.Hour)
	}

	origin := strings.TrimSpace(header.Origin)
	destination := strings.TrimSpace(header.Destination)
	serviceModa := strings.TrimSpace(header.ServiceModa)
	serviceType := strings.TrimSpace(header.ServiceType)
	chargeUom := strings.TrimSpace(header.ChargeUom)
	for _, required := range []struct{ name, value string }{
		{"Origin", origin}, {"Destination", destination}, {"Service Moda", serviceModa},
		{"Service Type", serviceType}, {"Charge UOM", chargeUom},
	} {
		if required.value == "" { return fmt.Errorf("SPK %s is required before loading this order to TMS", required.name) }
	}
	const jobType = "NORMAL"
	vendor := strings.TrimSpace(header.TransporterCode)
	if vendor == "" {
		vendor = "ALBA_INABATA"
	}
	truckSize := strings.TrimSpace(header.TruckSize)
	if truckSize == "" {
		truckSize = "2T"
	}

	payload := tmsExternalJobRequest{
		Job: tmsJobHeader{
			VendorPlan: vendor, VendorActual: vendor,
			PickupDate: pickup, DeliveryDate: delivery,
			Origin: origin, Destination: destination, TruckSize: truckSize,
			ServiceModa: serviceModa, ServiceType: serviceType, ChargeUom: chargeUom,
			TruckId: header.TruckNo, DriverName: header.Driver, MultiDrop: strings.EqualFold(strings.TrimSpace(header.OrderType), "MULTI DROP"),
			RitaseSequence: 1, JobType: jobType,
		},
		Orders: make([]tmsJobOrder, 0, len(details)),
	}

	for i, detail := range details {
		var outbound models.OutboundHeader
		if err := db.Preload("OutboundDetails.Product").First(&outbound, "id = ?", uint64(detail.OutboundID)).Error; err != nil {
			return fmt.Errorf("load DO %s from outbound: %w", detail.ShipmentID, err)
		}
		customerGroup := strings.TrimSpace(outbound.OwnerCode)
		if customerGroup == "" {
			return fmt.Errorf("DO %s has no owner code to use as customer group", detail.ShipmentID)
		}
		if i == 0 {
			payload.Job.CustomerGroup = customerGroup
		}

		invoiceNo := strings.TrimSpace(detail.ShipmentID)
		if invoiceNo == "" {
			invoiceNo = strings.TrimSpace(outbound.OutboundNo)
		}
		if invoiceNo == "" {
			return fmt.Errorf("DO at drop %d has no invoice/shipment number", i+1)
		}

		warehouse := strings.TrimSpace(outbound.WhsCode)
		if warehouse == "" {
			warehouse = "NWW1-NRML"
		}
		consignee := strings.TrimSpace(detail.DelivTo)
		if consignee == "" {
			consignee = strings.TrimSpace(outbound.DelivTo)
		}

		items := make([]tmsJobItem, 0, len(outbound.OutboundDetails))
		for _, outboundItem := range outbound.OutboundDetails {
			qty := int(math.Round(outboundItem.Quantity))
			if qty < 1 {
				continue
			}
			name := strings.TrimSpace(outboundItem.Product.ItemName)
			if name == "" {
				name = strings.TrimSpace(outboundItem.ItemCode)
			}
			unit := strings.TrimSpace(outboundItem.Uom)
			if unit == "" {
				unit = "CTN"
			}
			items = append(items, tmsJobItem{
				Name: name, Category: "GENERAL", Unit: unit,
				Length: int(math.Round(outboundItem.Product.Length)),
				Width:  int(math.Round(outboundItem.Product.Width)),
				Height: int(math.Round(outboundItem.Product.Height)), Weight: outboundItem.Product.Weight,
				Quantity: qty, UnitQuantity: qty, PackageQuantity: qty,
				Address: outbound.DelivAddress,
			})
		}
		if len(items) == 0 {
			return fmt.Errorf("DO %s has no item lines to send", invoiceNo)
		}

		payload.Orders = append(payload.Orders, tmsJobOrder{
			CustomerGroup: customerGroup, WarehouseCode: warehouse, InvoiceNo: invoiceNo,
			ConsigneeCode: consignee, Origin: origin, Destination: destination,
			TruckSize: truckSize, ServiceModa: serviceModa, ServiceType: serviceType,
			ChargeUom: chargeUom, TotalPackages: float64(detail.QtyKoli),
			DropSequence: i + 1, Items: items,
		})
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode TMS job payload: %w", err)
	}
	req, err := http.NewRequest(http.MethodPost, config.TMSExternalJobsURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create TMS request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", config.TMSExternalJobsAPIKey)

	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("send job to TMS: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		responseBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("TMS returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(responseBody)))
	}
	return nil
}

func parseTMSDate(primary, secondary string, fallback time.Time) time.Time {
	for _, value := range []string{primary, secondary} {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02", "02/01/2006"} {
			if parsed, err := time.ParseInLocation(layout, value, time.Local); err == nil {
				return parsed
			}
		}
	}
	return fallback
}
