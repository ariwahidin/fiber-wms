package item_controller

import (
	"errors"
	"fiber-app/models"
	"fiber-app/repositories"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/go-playground/validator"
	"github.com/gofiber/fiber/v2"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

type ProductController struct {
	DB *gorm.DB
}

func NewProductController(DB *gorm.DB) *ProductController {
	return &ProductController{DB: DB}
}

// Use a struct (not package-level var) to avoid shared state between requests
type productInputStruct struct {
	ID           uint    `json:"id"`
	ItemCode     string  `json:"item_code" validate:"required,min=3"`
	ItemName     string  `json:"item_name" validate:"required,min=3"`
	UnitModel    string  `json:"unit_model"`
	CBM          float64 `json:"cbm"`
	GMC          string  `json:"gmc" validate:"required,min=6"`
	EANCarton    *string `json:"ean_carton"`
	EANGross     *string `json:"ean_gross"`
	EANBox       *string `json:"ean_box"`
	EANDozen     *string `json:"ean_dozen"`
	EANCase      *string `json:"ean_case"`
	EANSet       *string `json:"ean_set"`
	EANPack      *string `json:"ean_pack"`
	Width        float64 `json:"width"`
	Length       float64 `json:"length"`
	Height       float64 `json:"height"`
	Weight       float64 `json:"weight"`
	Color        string  `json:"color"`
	Group        string  `json:"group"`
	QtyPerCarton int     `json:"qty_per_carton"`
	Category     string  `json:"category"`
	SubCategory  string  `json:"sub_category"`
	Serial       string  `json:"serial" validate:"required,min=1"`
	Waranty      string  `json:"waranty" validate:"required,min=1"`
	Adaptor      string  `json:"adaptor" validate:"required,min=1"`
	ManualBook   string  `json:"manual_book" validate:"required,min=1"`
	Uom          string  `json:"uom" validate:"required,min=1"`
	OwnerCode    string  `json:"owner_code" validate:"required,min=3"`
	UserDef1     string  `json:"user_def1"`
	UserDef2     string  `json:"user_def2"`
	UserDef3     string  `json:"user_def3"`

	// Additional fields
	ItemCode2       string  `json:"item_code2"`
	ItemCode3       string  `json:"item_code3"`
	PcsPeBox        int     `json:"pcs_per_box"`
	PcsPerDozen     int     `json:"pcs_per_dozen"`
	PcsPerSet       int     `json:"pcs_per_set"`
	PcsPerPack      int     `json:"pcs_per_pack"`
	PcsPerCase      int     `json:"pcs_per_case"`
	PcsPerGross     int     `json:"pcs_per_gross"`
	CbmPerCarton    float64 `json:"cbm_per_carton"`
	CbmPerPcs       float64 `json:"cbm_per_pcs"`
	TonagePerCarton float64 `json:"tonage_per_carton"`
	TonagePerPcs    float64 `json:"tonage_per_pcs"`
}

func (c *ProductController) CreateProduct(ctx *fiber.Ctx) error {
	var input productInputStruct
	if err := ctx.BodyParser(&input); err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if err := validator.New().Struct(input); err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	userID := int(ctx.Locals("userID").(float64))
	product := productFromInput(input, userID)
	err := c.DB.Transaction(func(tx *gorm.DB) error {
		var owner models.Owner
		if err := tx.Where("code = ?", product.OwnerCode).First(&owner).Error; err != nil {
			return fmt.Errorf("owner code '%s' not found", product.OwnerCode)
		}
		var uom models.Uom
		if err := tx.Where("code = ?", product.Uom).First(&uom).Error; err != nil {
			return fmt.Errorf("UOM '%s' not found", product.Uom)
		}
		var count int64
		if err := tx.Model(&models.Product{}).Where("item_code = ?", product.ItemCode).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return fmt.Errorf("Item code already exists")
		}
		if err := validateSubCategory(tx, product.Category, product.SubCategory); err != nil {
			return err
		}
		if err := tx.Create(&product).Error; err != nil {
			return err
		}
		return syncProductUOMConversions(tx, &product, userID)
	})
	if err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	return ctx.Status(fiber.StatusCreated).JSON(fiber.Map{"success": true, "message": "Product created successfully", "data": product})
}

func (c *ProductController) GetProductByID(ctx *fiber.Ctx) error {
	id, err := ctx.ParamsInt("id")
	if err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid ID"})
	}

	var result models.Product
	if err := c.DB.First(&result, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ctx.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Product not found"})
		}
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{"success": true, "message": "Product found", "data": result})
}

func (c *ProductController) LookupProduct(ctx *fiber.Ctx) error {
	barcode := strings.TrimSpace(ctx.Query("barcode"))
	sku := strings.TrimSpace(ctx.Query("sku"))

	if barcode == "" && sku == "" {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "message": "barcode or sku query param is required"})
	}

	var product models.Product
	var err error
	var scannedUom string
	if sku != "" {
		err = c.DB.Where("item_code = ?", sku).First(&product).Error
	} else {
		err = c.DB.Where("barcode = ? OR gmc = ?", barcode, barcode).First(&product).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			var conversions []models.UomConversion
			if conversionErr := c.DB.Where("ean = ?", barcode).Order("id ASC").Limit(2).Find(&conversions).Error; conversionErr != nil {
				return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to look up EAN"})
			}
			if len(conversions) > 1 {
				return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "message": "EAN is assigned to multiple UOM conversions"})
			}
			if len(conversions) == 1 {
				scannedUom = conversions[0].FromUom
				err = c.DB.Where("item_code = ?", conversions[0].ItemCode).First(&product).Error
			}
		}
	}

	if err != nil {
		return ctx.Status(fiber.StatusNotFound).JSON(fiber.Map{"success": false, "message": "Product not found"})
	}

	if scannedUom == "" {
		scannedUom = product.Uom
	}
	conversionRate := 1.0
	if scannedUom != "" && !strings.EqualFold(scannedUom, product.Uom) {
		conversion, conversionErr := repositories.NewUomRepository(c.DB).ConversionQty(product.ItemCode, 1, scannedUom)
		if conversionErr != nil || conversion.Rate <= 0 || math.IsNaN(conversion.Rate) || math.IsInf(conversion.Rate, 0) {
			return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "message": "Invalid UOM conversion for scanned EAN"})
		}
		conversionRate = conversion.Rate
	}

	type productLookupResult struct {
		models.Product
		ScanUom        string  `json:"scan_uom"`
		BaseUom        string  `json:"base_uom"`
		ConversionRate float64 `json:"conversion_rate"`
	}

	return ctx.JSON(fiber.Map{
		"success": true,
		"data": productLookupResult{
			Product:        product,
			ScanUom:        scannedUom,
			BaseUom:        product.Uom,
			ConversionRate: conversionRate,
		},
	})
}

func (c *ProductController) UpdateProduct(ctx *fiber.Ctx) error {
	id, err := ctx.ParamsInt("id")
	if err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid ID"})
	}
	var input productInputStruct
	if err := ctx.BodyParser(&input); err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if err := validator.New().Struct(input); err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	userID := int(ctx.Locals("userID").(float64))
	var updated models.Product
	err = c.DB.Transaction(func(tx *gorm.DB) error {
		var product models.Product
		if err := tx.First(&product, id).Error; err != nil {
			return err
		}
		if input.ItemCode != product.ItemCode {
			var duplicate int64
			if err := tx.Model(&models.Product{}).Where("item_code = ? AND id <> ?", input.ItemCode, id).Count(&duplicate).Error; err != nil {
				return err
			}
			if duplicate > 0 {
				return fmt.Errorf("Item code already exists")
			}
		}
		var owner models.Owner
		if err := tx.Where("code = ?", input.OwnerCode).First(&owner).Error; err != nil {
			return fmt.Errorf("Owner code '%s' not found", input.OwnerCode)
		}
		var uom models.Uom
		if err := tx.Where("code = ?", input.Uom).First(&uom).Error; err != nil {
			return fmt.Errorf("UOM '%s' not found", input.Uom)
		}
		if err := validateSubCategory(tx, input.Category, input.SubCategory); err != nil {
			return err
		}

		// Completed inbound history prevents changing the product identity/base UOM,
		// but it must not prevent changing the current master EAN (GMC).
		identityChanged := input.ItemCode != product.ItemCode || input.Uom != product.Uom
		if identityChanged {
			var inboundDetails []models.InboundDetail
			if err := tx.Where("item_id = ?", id).Find(&inboundDetails).Error; err != nil {
				return err
			}
			if len(inboundDetails) > 0 {
				inboundNos := make([]string, 0, len(inboundDetails))
				for _, d := range inboundDetails {
					inboundNos = append(inboundNos, d.InboundNo)
				}
				var completeCount int64
				if err := tx.Model(&models.InboundHeader{}).Where("inbound_no IN ? AND status = ?", inboundNos, "complete").Count(&completeCount).Error; err != nil {
					return err
				}
				if completeCount > 0 {
					return fmt.Errorf("Item has completed inbound transactions; Item Code and base UOM cannot be changed")
				}
			}
		}
		if input.GMC != product.GMC {
			// Update only inbound details whose headers are not complete. Completed
			// inbound rows retain the barcode captured when the transaction finished.
			if err := updateNonCompletedInboundBarcodes(tx, product.ID, input.GMC); err != nil {
				return fmt.Errorf("update non-completed inbound barcode: %w", err)
			}
		}
		newProduct := productFromInput(input, userID)
		if input.EANCarton == nil {
			newProduct.EANCarton = product.EANCarton
		}
		if input.EANGross == nil {
			newProduct.EANGross = product.EANGross
		}
		if input.EANBox == nil {
			newProduct.EANBox = product.EANBox
		}
		if input.EANDozen == nil {
			newProduct.EANDozen = product.EANDozen
		}
		if input.EANCase == nil {
			newProduct.EANCase = product.EANCase
		}
		if input.EANSet == nil {
			newProduct.EANSet = product.EANSet
		}
		if input.EANPack == nil {
			newProduct.EANPack = product.EANPack
		}
		newProduct.CBM = calculateCBM(input.Width, input.Length, input.Height)
		if input.ItemCode != product.ItemCode {
			var oldConversions []models.UomConversion
			if err := tx.Where("item_code = ?", product.ItemCode).Find(&oldConversions).Error; err != nil {
				return err
			}
			for _, conv := range oldConversions {
				if conv.IsLocked {
					return fmt.Errorf("Item Code cannot be changed because UOM conversion %s is locked", conv.FromUom)
				}
			}
			if err := tx.Model(&models.UomConversion{}).Where("item_code = ?", product.ItemCode).Updates(map[string]interface{}{"item_code": input.ItemCode, "item_id": product.ID, "updated_at": time.Now(), "updated_by": userID}).Error; err != nil {
				return err
			}
		}
		newProduct.ID = product.ID
		newProduct.ProductNumber = product.ProductNumber
		newProduct.CreatedAt = product.CreatedAt
		newProduct.CreatedBy = product.CreatedBy
		updates := productUpdateMap(newProduct, userID)
		if err := tx.Model(&models.Product{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			return err
		}
		newProduct.ID = product.ID
		if err := syncProductUOMConversions(tx, &newProduct, userID); err != nil {
			return err
		}
		if input.GMC != product.GMC {
			if err := tx.Model(&models.Inventory{}).Where("item_code = ? AND qty_available > 0", product.ItemCode).Update("barcode", input.GMC).Error; err != nil {
				return err
			}
		}
		if err := tx.First(&updated, id).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ctx.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Product not found"})
		}
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{"success": true, "message": "Product updated successfully", "data": updated})
}

func (c *ProductController) GetAllProducts(ctx *fiber.Ctx) error {
	var products []models.Product
	query := c.DB.Order("item_code ASC")
	if owner := ctx.Query("owner"); owner != "" {
		query = query.Where("owner_code = ?", owner)
	}
	if err := query.Find(&products).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{"success": true, "message": "Products found", "data": products})
}

type ProductWithStock struct {
	models.Product
	QtyAvailable float64 `json:"qty_available"`
}

func (c *ProductController) GetAllProductsWithStock(ctx *fiber.Ctx) error {
	var products []ProductWithStock

	query := c.DB.Table("products").
		Select(`products.*, 0 as qty_available`).
		Order("products.item_code ASC")

	if owner := ctx.Query("owner"); owner != "" {
		query = query.Where("products.owner_code = ?", owner)
	}

	if err := query.Find(&products).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{"success": true, "message": "Products found", "data": products})
}

func (c *ProductController) GetAllCategory(ctx *fiber.Ctx) error {
	var categories []models.Category
	if err := c.DB.Find(&categories).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{"success": true, "message": "Categories found", "data": categories})
}

func (c *ProductController) DeleteProduct(ctx *fiber.Ctx) error {
	id, err := ctx.ParamsInt("id")
	if err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid ID"})
	}

	var product models.Product
	if err := c.DB.First(&product, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ctx.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Product not found"})
		}
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	// Block delete if used in transactions
	var inboundDetail models.InboundDetail
	if err := c.DB.Where("item_id = ?", id).First(&inboundDetail).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
		}
	}
	if inboundDetail.ID > 0 {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Item already used in transaction"})
	}

	if err := c.DB.Delete(&product).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{"success": true, "message": "Product deleted successfully"})
}

// ===============================================================================
// Excel Upload
// ===============================================================================

type ExcelUploadResult struct {
	TotalRows     int      `json:"total_rows"`
	SuccessCount  int      `json:"success_count"`
	InsertedCount int      `json:"inserted_count"`
	UpdatedCount  int      `json:"updated_count"`
	SkippedCount  int      `json:"skipped_count"`
	ErrorCount    int      `json:"error_count"`
	SkippedItems  []string `json:"skipped_items"`
	ErrorMessages []string `json:"error_messages"`
}

func (c *ProductController) CreateProductFromExcelFile(ctx *fiber.Ctx) error {
	file, err := ctx.FormFile("file")
	if err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "error": "File is required"})
	}
	if !strings.HasSuffix(strings.ToLower(file.Filename), ".xlsx") && !strings.HasSuffix(strings.ToLower(file.Filename), ".xls") {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "error": "Only Excel files (.xlsx, .xls) are allowed"})
	}
	stream, err := file.Open()
	if err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "error": "Failed to open file"})
	}
	defer stream.Close()

	f, err := excelize.OpenReader(stream)
	if err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "error": "Failed to read Excel file"})
	}
	defer f.Close()

	// Always target the Product master sheet explicitly. Do not depend on tab order.
	sheetName := ""
	for _, name := range f.GetSheetList() {
		if strings.EqualFold(strings.TrimSpace(name), "Products") {
			sheetName = name
			break
		}
	}
	if sheetName == "" {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "error": "Sheet 'Products' was not found in the uploaded workbook"})
	}

	rows, err := f.GetRows(sheetName)
	if err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "error": "Failed to read sheet 'Products'"})
	}
	if len(rows) < 2 {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "error": "Sheet 'Products' must contain a header and at least one data row"})
	}
	if len(rows[0]) < 17 || !strings.EqualFold(strings.TrimSpace(rows[0][0]), "ITEM_CODE") || !strings.EqualFold(strings.TrimSpace(rows[0][6]), "EAN") {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "error": "Invalid Products sheet header. Expected ITEM_CODE in column A and EAN in column G, with the existing Product column order."})
	}

	result := ExcelUploadResult{TotalRows: len(rows) - 1, SkippedItems: []string{}, ErrorMessages: []string{}}
	userID := int(ctx.Locals("userID").(float64))
	seen := map[string]int{}

	// One transaction covers the upload. Each row uses GORM's nested Transaction,
	// which creates a savepoint instead of attempting an unsupported nested Begin().
	tx := c.DB.Begin()
	if tx.Error != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "error": tx.Error.Error()})
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
			panic(r)
		}
	}()

	for i, row := range rows[1:] {
		rowNum := i + 2
		cell := func(idx int) string {
			if idx < 0 || idx >= len(row) {
				return ""
			}
			return strings.TrimSpace(row[idx])
		}
		if len(row) == 0 || cell(0) == "" {
			continue
		}

		itemCode := strings.ToUpper(cell(0))
		if first, ok := seen[itemCode]; ok {
			result.ErrorCount++
			result.ErrorMessages = append(result.ErrorMessages, fmt.Sprintf("Row %d: duplicate ITEM_CODE '%s' (first seen at row %d)", rowNum, itemCode, first))
			continue
		}
		seen[itemCode] = rowNum

		if len(rows[0]) < 17 {
			result.ErrorCount++
			result.ErrorMessages = append(result.ErrorMessages, fmt.Sprintf("Row %d: insufficient columns (minimum 17)", rowNum))
			continue
		}

		input := productInputStruct{
			ItemCode: itemCode, ItemName: cell(1), UnitModel: cell(2), Width: parseFloat(cell(3)), Length: parseFloat(cell(4)), Height: parseFloat(cell(5)),
			GMC: strings.ToUpper(cell(6)), Weight: parseFloat(cell(7)), Color: cell(8), Group: cell(9), Category: cell(10), Serial: strings.ToUpper(cell(11)),
			Waranty: strings.ToUpper(cell(12)), Adaptor: strings.ToUpper(cell(13)), ManualBook: strings.ToUpper(cell(14)), Uom: strings.ToUpper(cell(15)), OwnerCode: strings.ToUpper(cell(16)),
			ItemCode2: strings.ToUpper(cell(17)), ItemCode3: strings.ToUpper(cell(18)), PcsPeBox: parseInt(cell(19)), PcsPerDozen: parseInt(cell(20)), PcsPerSet: parseInt(cell(21)),
			PcsPerPack: parseInt(cell(22)), PcsPerCase: parseInt(cell(23)), PcsPerGross: parseInt(cell(24)), CbmPerCarton: parseFloat(cell(25)), CbmPerPcs: parseFloat(cell(26)),
			TonagePerCarton: parseFloat(cell(27)), TonagePerPcs: parseFloat(cell(28)), QtyPerCarton: parseInt(cell(29)),
		}
		// A current template has seven EAN columns (AE:AK). Empty cells deliberately
		// clear the matching optional EAN; legacy templates preserve existing values.
		if len(rows[0]) >= 37 {
			input.EANCarton = stringPtr(strings.ToUpper(cell(30)))
			input.EANGross = stringPtr(strings.ToUpper(cell(31)))
			input.EANBox = stringPtr(strings.ToUpper(cell(32)))
			input.EANDozen = stringPtr(strings.ToUpper(cell(33)))
			input.EANCase = stringPtr(strings.ToUpper(cell(34)))
			input.EANSet = stringPtr(strings.ToUpper(cell(35)))
			input.EANPack = stringPtr(strings.ToUpper(cell(36)))
		}
		// New optional fields are appended after package EANs. Older workbooks
		// remain valid and simply leave these values unchanged/blank.
		if len(rows[0]) >= 41 {
			input.SubCategory = cell(37)
			input.UserDef1 = cell(38)
			input.UserDef2 = cell(39)
			input.UserDef3 = cell(40)
		}

		if input.ItemName == "" || input.GMC == "" || input.Serial == "" || input.Waranty == "" || input.Adaptor == "" || input.ManualBook == "" || input.Uom == "" || input.OwnerCode == "" {
			result.ErrorCount++
			result.ErrorMessages = append(result.ErrorMessages, fmt.Sprintf("Row %d: missing required fields (GMC/EAN PCS cannot be blank)", rowNum))
			continue
		}

		var owner models.Owner
		if err := tx.Where("code = ?", input.OwnerCode).First(&owner).Error; err != nil {
			result.ErrorCount++
			result.ErrorMessages = append(result.ErrorMessages, fmt.Sprintf("Row %d: owner '%s' not found", rowNum, input.OwnerCode))
			continue
		}
		var uom models.Uom
		if err := tx.Where("code = ?", input.Uom).First(&uom).Error; err != nil {
			result.ErrorCount++
			result.ErrorMessages = append(result.ErrorMessages, fmt.Sprintf("Row %d: UOM '%s' not found", rowNum, input.Uom))
			continue
		}
		if err := validateSubCategory(tx, input.Category, input.SubCategory); err != nil {
			result.ErrorCount++
			result.ErrorMessages = append(result.ErrorMessages, fmt.Sprintf("Row %d: %s", rowNum, err.Error()))
			continue
		}

		input.CBM = calculateCBM(input.Width, input.Length, input.Height)
		var existingProduct models.Product
		findErr := tx.Where("item_code = ?", itemCode).First(&existingProduct).Error
		isExisting := findErr == nil

		rowErr := tx.Transaction(func(rowTx *gorm.DB) error {
			candidate := productFromInput(input, userID)
			if isExisting {
				product := existingProduct
				if len(rows[0]) < 41 {
					candidate.SubCategory = product.SubCategory
					candidate.UserDef1, candidate.UserDef2, candidate.UserDef3 = product.UserDef1, product.UserDef2, product.UserDef3
				}

				// Old templates preserve fields that were not part of their schema.
				if len(rows[0]) < 30 {
					candidate.ItemCode2 = product.ItemCode2
					candidate.ItemCode3 = product.ItemCode3
					candidate.PcsPeBox = product.PcsPeBox
					candidate.PcsPerDozen = product.PcsPerDozen
					candidate.PcsPerSet = product.PcsPerSet
					candidate.PcsPerPack = product.PcsPerPack
					candidate.PcsPerCase = product.PcsPerCase
					candidate.PcsPerGross = product.PcsPerGross
					candidate.CbmPerCarton = product.CbmPerCarton
					candidate.CbmPerPcs = product.CbmPerPcs
					candidate.TonagePerCarton = product.TonagePerCarton
					candidate.TonagePerPcs = product.TonagePerPcs
					candidate.QtyPerCarton = product.QtyPerCarton
				}
				if input.EANCarton == nil {
					candidate.EANCarton = product.EANCarton
				}
				if input.EANGross == nil {
					candidate.EANGross = product.EANGross
				}
				if input.EANBox == nil {
					candidate.EANBox = product.EANBox
				}
				if input.EANDozen == nil {
					candidate.EANDozen = product.EANDozen
				}
				if input.EANCase == nil {
					candidate.EANCase = product.EANCase
				}
				if input.EANSet == nil {
					candidate.EANSet = product.EANSet
				}
				if input.EANPack == nil {
					candidate.EANPack = product.EANPack
				}

				// Completed inbound history blocks Item Code/base UOM changes only.
				// GMC is the current master EAN and can be changed independently.
				if candidate.ItemCode != product.ItemCode || candidate.Uom != product.Uom {
					var inboundDetails []models.InboundDetail
					if err := rowTx.Where("item_id = ?", product.ID).Find(&inboundDetails).Error; err != nil {
						return fmt.Errorf("inbound lookup: %w", err)
					}
					if len(inboundDetails) > 0 {
						inboundNos := make([]string, 0, len(inboundDetails))
						for _, d := range inboundDetails {
							inboundNos = append(inboundNos, d.InboundNo)
						}
						var completeCount int64
						if err := rowTx.Model(&models.InboundHeader{}).Where("inbound_no IN ? AND status = ?", inboundNos, "complete").Count(&completeCount).Error; err != nil {
							return fmt.Errorf("completed inbound lookup: %w", err)
						}
						if completeCount > 0 {
							return fmt.Errorf("completed inbound prevents changing item code/base UOM")
						}
					}
				}

				// Keep UOM conversion foreign keys coherent if ITEM_CODE is changed.
				if candidate.ItemCode != product.ItemCode {
					var oldConversions []models.UomConversion
					if err := rowTx.Where("item_code = ?", product.ItemCode).Find(&oldConversions).Error; err != nil {
						return fmt.Errorf("UOM conversion lookup: %w", err)
					}
					for _, conv := range oldConversions {
						if conv.IsLocked {
							return fmt.Errorf("ITEM_CODE cannot be changed because UOM conversion %s is locked", conv.FromUom)
						}
					}
					if err := rowTx.Model(&models.UomConversion{}).Where("item_code = ?", product.ItemCode).Updates(map[string]interface{}{
						"item_code": candidate.ItemCode, "item_id": product.ID, "updated_at": time.Now(), "updated_by": userID,
					}).Error; err != nil {
						return fmt.Errorf("rename UOM conversions: %w", err)
					}
				}

				candidate.ID = product.ID
				candidate.ProductNumber = product.ProductNumber
				candidate.CreatedAt = product.CreatedAt
				candidate.CreatedBy = product.CreatedBy
				if err := rowTx.Model(&models.Product{}).Where("id = ?", product.ID).Updates(productUpdateMap(candidate, userID)).Error; err != nil {
					return fmt.Errorf("update Product: %w", err)
				}

				if input.GMC != product.GMC {
					// Preserve completed inbound barcode history; update only open/non-completed rows.
					if err := updateNonCompletedInboundBarcodes(rowTx, product.ID, input.GMC); err != nil {
						return fmt.Errorf("update non-completed inbound barcode: %w", err)
					}
					if err := rowTx.Model(&models.Inventory{}).Where("item_code = ? AND qty_available > 0", product.ItemCode).Update("barcode", input.GMC).Error; err != nil {
						return fmt.Errorf("update inventory barcode: %w", err)
					}
				}
			} else if errors.Is(findErr, gorm.ErrRecordNotFound) {
				if err := rowTx.Create(&candidate).Error; err != nil {
					return fmt.Errorf("create Product: %w", err)
				}
			} else {
				return fmt.Errorf("lookup Product: %w", findErr)
			}

			if err := syncProductUOMConversions(rowTx, &candidate, userID); err != nil {
				return fmt.Errorf("UOM conversion: %w", err)
			}
			return nil
		})
		if rowErr != nil {
			result.ErrorCount++
			result.ErrorMessages = append(result.ErrorMessages, fmt.Sprintf("Row %d: %s", rowNum, rowErr.Error()))
			continue
		}

		if isExisting {
			result.UpdatedCount++
		} else {
			result.InsertedCount++
		}
		result.SuccessCount++
	}

	if err := tx.Commit().Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "error": "Failed to commit upload transaction: " + err.Error()})
	}
	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true,
		"message": fmt.Sprintf("Upload completed: %d inserted, %d updated, %d skipped, %d errors", result.InsertedCount, result.UpdatedCount, result.SkippedCount, result.ErrorCount),
		"data":    result,
	})
}

func parseFloat(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	var val float64
	fmt.Sscanf(s, "%f", &val)
	return val
}

func parseInt(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	value, err := strconv.Atoi(s)
	if err == nil {
		return value
	}
	// Accept Excel numeric values represented as decimals, e.g. "12.0".
	floatValue, floatErr := strconv.ParseFloat(s, 64)
	if floatErr != nil {
		return 0
	}
	return int(floatValue)
}

func calculateCBM(width, length, height float64) float64 {
	if width <= 0 || length <= 0 || height <= 0 {
		return 0
	}
	cbm := (width / 100) * (length / 100) * (height / 100)
	return math.Round(cbm*1000000) / 1000000
}

// ===============================================================================
// Export
// ===============================================================================

func (c *ProductController) ExportProduct(ctx *fiber.Ctx) error {
	type ExportRequest struct {
		OwnerCodes []string `json:"owner_codes"`
	}

	var req ExportRequest
	if err := ctx.BodyParser(&req); err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"success": false, "message": "Invalid request body"})
	}

	var products []models.Product
	query := c.DB.Model(&models.Product{})
	if len(req.OwnerCodes) > 0 {
		query = query.Where("owner_code IN ?", req.OwnerCodes)
	}

	if err := query.Order("item_code ASC").Find(&products).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to fetch products", "error": err.Error()})
	}

	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{"success": true, "message": "Products retrieved successfully", "data": products})
}

func (c *ProductController) GetOwnerCodes(ctx *fiber.Ctx) error {
	var ownerCodes []string
	if err := c.DB.Model(&models.Product{}).
		Distinct("owner_code").
		Where("owner_code IS NOT NULL AND owner_code != ''").
		Order("owner_code ASC").
		Pluck("owner_code", &ownerCodes).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"success": false, "message": "Failed to fetch owner codes"})
	}
	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{"success": true, "message": "Owner codes retrieved successfully", "data": ownerCodes})
}

// updateNonCompletedInboundBarcodes updates the current barcode only on inbound
// details whose parent inbound header is not complete. Completed inbound details
// are intentionally immutable so they retain the barcode captured historically.
func updateNonCompletedInboundBarcodes(tx *gorm.DB, itemID uint, barcode string) error {
	var inboundNos []string
	if err := tx.Model(&models.InboundDetail{}).
		Where("item_id = ?", itemID).
		Distinct().
		Pluck("inbound_no", &inboundNos).Error; err != nil {
		return err
	}
	if len(inboundNos) == 0 {
		return nil
	}

	var nonCompletedInboundNos []string
	if err := tx.Model(&models.InboundHeader{}).
		Where("inbound_no IN ? AND status <> ?", inboundNos, "complete").
		Distinct().
		Pluck("inbound_no", &nonCompletedInboundNos).Error; err != nil {
		return err
	}
	if len(nonCompletedInboundNos) == 0 {
		return nil
	}

	return tx.Model(&models.InboundDetail{}).
		Where("item_id = ? AND inbound_no IN ?", itemID, nonCompletedInboundNos).
		Update("barcode", barcode).Error
}

func stringPtr(v string) *string { return &v }
func stringValue(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// productFromInput maps the public API payload to the persisted Product model.
func productFromInput(in productInputStruct, userID int) models.Product {
	return models.Product{
		ItemCode: in.ItemCode, ItemName: in.ItemName, UnitModel: in.UnitModel, CBM: in.CBM, Barcode: in.GMC, GMC: in.GMC,
		EANCarton: stringValue(in.EANCarton), EANGross: stringValue(in.EANGross), EANBox: stringValue(in.EANBox), EANDozen: stringValue(in.EANDozen), EANCase: stringValue(in.EANCase), EANSet: stringValue(in.EANSet), EANPack: stringValue(in.EANPack),
		Width: in.Width, Length: in.Length, Height: in.Height, Weight: in.Weight, Color: in.Color, Group: in.Group, QtyPerCarton: in.QtyPerCarton,
		Category: in.Category, SubCategory: in.SubCategory, HasSerial: in.Serial, HasWaranty: in.Waranty, HasAdaptor: in.Adaptor, ManualBook: in.ManualBook, Uom: in.Uom, OwnerCode: in.OwnerCode,
		UserDef1: in.UserDef1, UserDef2: in.UserDef2, UserDef3: in.UserDef3, ItemCode2: in.ItemCode2, ItemCode3: in.ItemCode3, PcsPeBox: in.PcsPeBox, PcsPerDozen: in.PcsPerDozen,
		PcsPerSet: in.PcsPerSet, PcsPerPack: in.PcsPerPack, PcsPerCase: in.PcsPerCase, PcsPerGross: in.PcsPerGross,
		CbmPerCarton: in.CbmPerCarton, CbmPerPcs: in.CbmPerPcs, TonagePerCarton: in.TonagePerCarton, TonagePerPcs: in.TonagePerPcs, CreatedBy: userID,
	}
}

func productUpdateMap(p models.Product, userID int) map[string]interface{} {
	return map[string]interface{}{
		"item_code": p.ItemCode, "item_name": p.ItemName, "unit_model": p.UnitModel, "cbm": p.CBM, "gmc": p.GMC, "barcode": p.GMC,
		"ean_carton": p.EANCarton, "ean_gross": p.EANGross, "ean_box": p.EANBox, "ean_dozen": p.EANDozen, "ean_case": p.EANCase, "ean_set": p.EANSet, "ean_pack": p.EANPack,
		"group": p.Group, "category": p.Category, "sub_category": p.SubCategory, "width": p.Width, "length": p.Length, "height": p.Height, "weight": p.Weight, "color": p.Color,
		"qty_per_carton": p.QtyPerCarton, "has_serial": p.HasSerial, "has_waranty": p.HasWaranty, "has_adaptor": p.HasAdaptor, "manual_book": p.ManualBook,
		"uom": p.Uom, "owner_code": p.OwnerCode, "user_def1": p.UserDef1, "user_def2": p.UserDef2, "user_def3": p.UserDef3, "item_code2": p.ItemCode2, "item_code3": p.ItemCode3,
		"pcs_pe_box": p.PcsPeBox, "pcs_per_dozen": p.PcsPerDozen, "pcs_per_set": p.PcsPerSet, "pcs_per_pack": p.PcsPerPack, "pcs_per_case": p.PcsPerCase, "pcs_per_gross": p.PcsPerGross,
		"cbm_per_carton": p.CbmPerCarton, "cbm_per_pcs": p.CbmPerPcs, "tonage_per_carton": p.TonagePerCarton, "tonage_per_pcs": p.TonagePerPcs,
		"updated_at": time.Now(), "updated_by": userID,
	}
}

// Synchronize the base and package barcodes. Package conversion rates are always
// expressed as the number of PCS in one package UOM.
func syncProductUOMConversions(tx *gorm.DB, p *models.Product, userID int) error {
	type conversionSpec struct {
		uom, ean string
		rate     float64
		base     bool
	}
	specs := []conversionSpec{
		{p.Uom, p.GMC, 1, true},
		{"CARTON", p.EANCarton, float64(p.QtyPerCarton), false},
		{"GROSS", p.EANGross, float64(p.PcsPerGross), false},
		{"BOX", p.EANBox, float64(p.PcsPeBox), false},
		{"DOZEN", p.EANDozen, float64(p.PcsPerDozen), false},
		{"CASE", p.EANCase, float64(p.PcsPerCase), false},
		{"SET", p.EANSet, float64(p.PcsPerSet), false},
		{"PACK", p.EANPack, float64(p.PcsPerPack), false},
	}
	for _, spec := range specs {
		if spec.uom == "" {
			return fmt.Errorf("UOM code is empty")
		}
		toUOM := "PCS"
		if spec.base {
			toUOM = p.Uom
		}
		if strings.TrimSpace(spec.ean) == "" {
			var old []models.UomConversion
			if err := tx.Where("item_code = ? AND from_uom = ? AND to_uom = ?", p.ItemCode, spec.uom, toUOM).Find(&old).Error; err != nil {
				return err
			}
			for _, v := range old {
				if v.IsLocked {
					return fmt.Errorf("UOM conversion %s is locked; cannot clear its EAN", spec.uom)
				}
				if err := tx.Delete(&v).Error; err != nil {
					return err
				}
			}
			continue
		}
		if spec.rate <= 0 {
			return fmt.Errorf("EAN for %s is set but its PCS conversion quantity must be greater than zero", spec.uom)
		}
		var uom models.Uom
		if err := tx.Where("code = ?", spec.uom).First(&uom).Error; err != nil {
			return fmt.Errorf("UOM '%s' not found", spec.uom)
		}
		if !spec.base {
			var pcs models.Uom
			if err := tx.Where("code = ?", "PCS").First(&pcs).Error; err != nil {
				return fmt.Errorf("UOM 'PCS' not found")
			}
		}
		var duplicate models.UomConversion
		err := tx.Where("item_code = ? AND ean = ? AND id <> ?", p.ItemCode, spec.ean, 0).First(&duplicate).Error
		if err == nil && duplicate.FromUom != spec.uom {
			return fmt.Errorf("EAN '%s' is already assigned to UOM '%s'", spec.ean, duplicate.FromUom)
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var existing []models.UomConversion
		if err := tx.Where("item_code = ? AND from_uom = ? AND to_uom = ?", p.ItemCode, spec.uom, toUOM).Find(&existing).Error; err != nil {
			return err
		}
		if len(existing) > 1 {
			return fmt.Errorf("multiple conversion records exist for %s; resolve duplicates before saving Product", spec.uom)
		}
		if len(existing) == 1 {
			v := existing[0]
			if v.IsLocked && (v.Ean != spec.ean || v.ConversionRate != spec.rate || v.IsBase != spec.base) {
				return fmt.Errorf("UOM conversion %s is locked and differs from Product master", spec.uom)
			}
			if !v.IsLocked {
				if err := tx.Model(&v).Updates(map[string]interface{}{"item_id": p.ID, "ean": spec.ean, "conversion_rate": spec.rate, "is_base": spec.base, "updated_at": time.Now(), "updated_by": userID}).Error; err != nil {
					return err
				}
			}
		} else {
			v := models.UomConversion{ItemID: p.ID, ItemCode: p.ItemCode, Ean: spec.ean, FromUom: spec.uom, ToUom: toUOM, ConversionRate: spec.rate, IsBase: spec.base, CreatedBy: userID, UpdatedBy: userID, CreatedAt: time.Now(), UpdatedAt: time.Now()}
			if err := tx.Create(&v).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
