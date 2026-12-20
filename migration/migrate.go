package migration

import (
	"fiber-app/models"
	"fiber-app/models/integration"
	"fiber-app/models/notification"
	"fiber-app/models/report_builder"
	"fiber-app/models/report_mailer"

	rpt_builder2 "fiber-app/models/rpt_builder"

	"gorm.io/gorm"
)

func Migrate(db *gorm.DB) error {
	return db.AutoMigrate()
}

func MigrateWMS(db *gorm.DB) error {
	if err := db.AutoMigrate(
		&models.User{},
		&models.ForgotPasswordConfig{},
		&models.PasswordResetToken{},
		&models.Role{},
		&models.Permission{},
		&models.Product{},
		&models.ProductNumberCounter{},
		&models.Customer{},
		&models.Supplier{},
		&models.InboundHeader{},
		&models.InboundDetail{},
		&models.InboundSerial{},
		&models.InboundReference{},
		&models.Transporter{},
		&models.Truck{},
		&models.Origin{},
		&models.Inventory{},
		&models.InventorySerial{},
		&models.InventoryMovement{},
		&models.Warehouse{},
		&models.QaStatus{},
		&models.InboundBarcode{},
		&models.Receiving{},
		&models.FileLog{},
		&models.OutboundHeader{},
		&models.OutboundDetail{},
		&models.OutboundDetailHandling{},
		&models.OutboundPicking{},
		&models.OutboundFile{},
		&models.ListOrderPart{},
		&models.OrderHeader{},
		&models.City{},
		&models.ServiceModa{},
		&models.ServiceType{},
		&models.ChargeUom{},
		&models.OrderDetail{},
		&models.OrderShipmentScan{},
		&models.Uom{},
		&models.StockTakeBatch{},
		&models.StockTake{},
		&models.StockTakeItem{},
		&models.StockTakeBarcode{},
		&models.Menu{},
		&models.OrderConsole{},
		&models.OutboundBarcode{},
		&models.OutboundSerial{},
		&models.OutboundPacking{},
		&models.Category{},
		&models.SubCategory{},
		&models.TransactionHistory{},
		&models.UomConversion{},
		&models.Division{},
		&models.Location{},
		&models.Owner{},
		&models.OwnerQRConfig{},

		&models.MainVas{},
		&models.VasRate{},
		&models.Vas{},
		&models.VasDetail{},
		&models.OutboundVas{},
		&models.InventoryPolicy{},
		&models.IntegrationLog{},
		&models.LoginLog{},
		&models.ItemPackaging{},
		&models.UserOwner{},
		&models.UserSession{},
		&models.LoginConflict{},
		&models.CompanyConfig{},

		&models.ProductRegister{},
		&models.MasterCarton{},
		&report_mailer.EmailConfig{},
		&report_mailer.Report{},
		&report_mailer.ReportRecipient{},
		&report_mailer.ReportSchedule{},
		&report_mailer.SendHistory{},
		&report_mailer.ReportQuery{},

		&notification.EmailNotification{},
		&notification.NotificationRecipient{},
		&notification.NotificationHistory{},

		&integration.Integration{},
		&integration.IntegrationConnection{},
		&integration.IntegrationRecipient{},
		&integration.IntegrationHistory{},

		&report_builder.RptReport{},
		&report_builder.RptReportField{},
		&report_builder.RptLayout{},
		&report_builder.RptLayoutColumn{},
		&report_builder.RptLayoutFilter{},
		&report_builder.RptDocumentConfig{},
		&models.OutboundPickingScan{},

		&models.ShopeeConfig{},
		&models.ShopeeWebhookLog{},

		&models.InventoryAdjustment{},
		&models.AdjustmentReasonCode{},
		&models.PrintLog{},
		&models.DeliveryHub{},

		&rpt_builder2.Rpt2Template{},
		&rpt_builder2.Rpt2Sheet{},
		&rpt_builder2.Rpt2Column{},
		&rpt_builder2.Rpt2Param{},
		&rpt_builder2.Rpt2UserColumnPref{},
		&rpt_builder2.Rpt2DownloadLog{},

		// surat jalan
		&models.SuratJalanHeader{},
		&models.SuratJalanDetail{},
		&models.SuratJalanPackage{},
		&models.SuratJalanEvent{},
	); err != nil {
		return err
	}

	// Product.BeforeCreate uses this singleton row to allocate product numbers.
	// Bootstrap it from existing products so both fresh and existing databases work.
	return db.Transaction(func(tx *gorm.DB) error {
		var maxNumber int
		if err := tx.Model(&models.Product{}).Select("COALESCE(MAX(product_number), 0)").Scan(&maxNumber).Error; err != nil {
			return err
		}
		var counter models.ProductNumberCounter
		err := tx.First(&counter, 1).Error
		if err == gorm.ErrRecordNotFound {
			return tx.Create(&models.ProductNumberCounter{ID: 1, LastNumber: maxNumber}).Error
		}
		if err != nil {
			return err
		}
		if counter.LastNumber < maxNumber {
			return tx.Model(&counter).Update("last_number", maxNumber).Error
		}
		return nil
	})
}
