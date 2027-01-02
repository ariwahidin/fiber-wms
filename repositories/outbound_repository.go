package repositories

import (
	"errors"
	"fiber-app/models"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type OutboundRepository struct {
	db *gorm.DB
}

type OutboundDetailList struct {
	OutboundDetailID int    `json:"outbound_detail_id"`
	OutboundID       int    `json:"outbound_id"`
	OutboundNo       string `json:"outbound_no"`
	DeliveryNo       string `json:"shipment_id"`
	CustomerCode     string `json:"customer_code"`
	CustomerName     string `json:"customer_name"`
	ItemID           int    `json:"item_id"`
	ItemCode         string `json:"item_code"`
	ItemName         string `json:"item_name"`
	HasSerial        string `json:"has_serial"`
	QtyReq           int    `json:"qty_req"`
	QtyScan          int    `json:"qty_scan"`
	WhsCode          string `json:"whs_code"`
	Uom              string `json:"uom"`
}

func NewOutboundRepository(db *gorm.DB) *OutboundRepository {
	return &OutboundRepository{db: db}
}

func (r *OutboundRepository) GenerateOutboundNumber() (string, error) {
	var lastOutbound models.OutboundHeader

	// Ambil outbound terakhir
	if err := r.db.Last(&lastOutbound).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", err
	}

	// Ambil tanggal sekarang dalam format YYMMDD
	now := time.Now()
	currentDate := now.Format("060102") // 06=YY, 01=MM, 02=DD

	var outboundNo string
	if lastOutbound.OutboundNo != "" && len(lastOutbound.OutboundNo) >= 12 {
		lastDatePart := lastOutbound.OutboundNo[2:8]
		lastSequenceStr := lastOutbound.OutboundNo[len(lastOutbound.OutboundNo)-4:]

		if currentDate != lastDatePart {
			// Tanggal berubah → reset nomor urut ke 1
			outboundNo = fmt.Sprintf("OB%s%04d", currentDate, 1)
		} else {
			// Tanggal sama → tambahkan nomor urut
			lastSequenceInt, _ := strconv.Atoi(lastSequenceStr)
			outboundNo = fmt.Sprintf("OB%s%04d", currentDate, lastSequenceInt+1)
		}
	} else {
		// Tidak ada outbound sebelumnya
		outboundNo = fmt.Sprintf("OB%s%04d", currentDate, 1)
	}

	return outboundNo, nil
}

func (r *OutboundRepository) GeneratePackingNumber() (string, error) {
	var lastPacking models.OutboundPacking

	// Ambil outbound terakhir
	if err := r.db.Last(&lastPacking).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", err
	}

	// Ambil tanggal sekarang dalam format YYMMDD
	now := time.Now()
	currentDate := now.Format("060102") // 06=YY, 01=MM, 02=DD

	var packingNo string
	if lastPacking.PackingNo != "" && len(lastPacking.PackingNo) >= 12 {
		lastDatePart := lastPacking.PackingNo[2:8]
		lastSequenceStr := lastPacking.PackingNo[len(lastPacking.PackingNo)-4:]

		if currentDate != lastDatePart {
			// Tanggal berubah → reset nomor urut ke 1
			packingNo = fmt.Sprintf("PA%s%04d", currentDate, 1)
		} else {
			// Tanggal sama → tambahkan nomor urut
			lastSequenceInt, _ := strconv.Atoi(lastSequenceStr)
			packingNo = fmt.Sprintf("PA%s%04d", currentDate, lastSequenceInt+1)
		}
	} else {
		// Tidak ada outbound sebelumnya
		packingNo = fmt.Sprintf("PA%s%04d", currentDate, 1)
	}

	return packingNo, nil
}

func (r *OutboundRepository) CreateItemOutbound(header *models.OutboundHeader, data *models.OutboundDetail, handlingUsed []HandlingDetailUsed) (uint, error) {

	fmt.Println("data Item : ", data)

	// Mulai transaksi
	tx := r.db.Begin()
	if tx.Error != nil {
		return 0, errors.New("failed to start transaction")
	}

	// Jika terjadi panic, rollback transaksi
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	if data.ID > 0 {
		if err := tx.Save(data).Error; err != nil {
			tx.Rollback()
			return 0, err
		}
	} else {
		if err := tx.Create(data).Error; err != nil {
			tx.Rollback()
			return 0, err
		}
	}

	sqlDelete := `DELETE FROM outbound_detail_handlings WHERE outbound_detail_id = ?`
	if err := tx.Exec(sqlDelete, data.ID).Error; err != nil {
		tx.Rollback()
		return 0, err
	}

	// Ambil ID yang baru saja diinsert
	outboundDetailID := data.ID

	// Insert ke Inbound Detail Handlings
	total_idr := 0
	for _, handling := range handlingUsed {
		inboundDetailHandling := models.OutboundDetailHandling{
			OutboundDetailId: int(outboundDetailID),
			HandlingUsed:     handling.HandlingUsed,
			RateIdr:          handling.RateIDR,
			CreatedBy:        int(data.CreatedBy),
		}

		total_idr += handling.RateIDR

		if err := tx.Create(&inboundDetailHandling).Error; err != nil {
			tx.Rollback()
			return 0, err
		}
	}

	// Update total_idr di outbound_detail
	if err := tx.Model(data).Where("id = ?", outboundDetailID).Update("total_vas", total_idr).Error; err != nil {
		tx.Rollback()
		return 0, err
	}

	// Commit transaksi
	if err := tx.Commit().Error; err != nil {
		return 0, err
	}

	return data.ID, nil
}

type OutboundList struct {
	ID                 uint    `json:"ID"`
	OutboundNo         string  `json:"outbound_no"`
	ShipmentID         string  `json:"shipment_id"`
	OwnerCode          string  `json:"owner_code"`
	OutboundDate       string  `json:"outbound_date"`
	OrderNo            string  `json:"order_no"`
	CustomerCode       string  `json:"customer_code"`
	CustomerName       string  `json:"customer_name"`
	TotalItem          int     `json:"total_item"`
	QtyReq             int     `json:"qty_req"`
	QtyPlan            int     `json:"qty_plan"`
	QtyPack            int     `json:"qty_pack"`
	TotalQty           int     `json:"total_qty"`
	Status             string  `json:"status"`
	DeliveryStatus     string  `json:"delivery_status"`
	TotalPrice         int     `json:"total_price"`
	DelivTo            string  `json:"deliv_to"`
	DelivToName        string  `json:"deliv_to_name"`
	DelivAddress       string  `json:"deliv_address"`
	DelivCity          string  `json:"deliv_city"`
	QtyKoli            int     `json:"qty_koli"`
	TotalCBM           float64 `json:"total_cbm"`
	UseVas             bool    `json:"use_vas"`
	OrderType          string  `json:"order_type"`
	Source             string  `json:"source"`
	RequirePickingScan bool    `json:"require_picking_scan"`
	RequirePackingScan bool    `json:"require_packing_scan"`
	ShippingProvider   string  `json:"shipping_provider"`
}

func (r *OutboundRepository) GetAllOutboundList() ([]OutboundList, error) {
	var outboundList []OutboundList

	sql := `WITH od AS (
	select outbound_id, count(outbound_id) as total_item, sum(p.cbm) as total_cbm,
    sum(quantity) as qty_req
    from outbound_details od
	inner join products as p on od.item_id = p.id
    group by outbound_id),
   ps AS(
		-- select * from outbound_pickings
		SELECT outbound_id, COUNT(item_id) AS total_item,  
		SUM(qty_display) AS qty_plan
		FROM outbound_pickings
		GROUP BY outbound_id
	),
	obc AS(
		SELECT  a.outbound_id, a.quantity, a.item_code, b.uom as uom_req, c.from_uom, c.to_uom, c.conversion_rate, a.quantity / c.conversion_rate as qty_display
		FROM outbound_barcodes a
		INNER JOIN outbound_details b on a.outbound_detail_id = b.id 
		INNER JOIN uom_conversions c on a.item_code = c.item_code and b.uom = c.from_uom
	),
	kd AS(
		SELECT outbound_id, SUM(qty_display) AS qty_pack
		FROM obc
		GROUP BY outbound_id
	),
	ord AS (
		SELECT 
		a.order_no, a.outbound_id, a.outbound_no, b.status
		FROM
		order_details a 
		inner join outbound_headers b on a.order_id = b.id
	)
   select a.id, a.outbound_no, 
			a.shipment_id, 
			a.status, a.owner_code, 
			a.shipment_id,
            a.outbound_date,
			a.order_type,
			ord.order_no,
			ord.status as delivery_status,
			a.customer_code,
            od.total_item, od.qty_req, COALESCE(ps.qty_plan, 0) AS qty_plan,
            COALESCE(kd.qty_pack, 0) AS qty_pack,
            cs.customer_name,
			a.deliv_to,
			cd.customer_name as deliv_to_name,
			cd.cust_addr1 as deliv_address,
			cd.cust_city as deliv_city,
			a.qty_koli,
			od.total_cbm,
			od.total_item,
			a.[source],
			a.shipping_provider
            from outbound_headers a
            left join od on a.id = od.outbound_id
            LEFT JOIN ps ON a.id = ps.outbound_id
            LEFT JOIN kd ON a.id = kd.outbound_id
            LEFT JOIN customers cs ON a.customer_code = cs.customer_code
			LEFT JOIN customers cd ON a.deliv_to = cd.customer_code
			LEFT JOIN ord ON a.id = ord.outbound_id
			order by a.id desc
		`

	if err := r.db.Raw(sql).Scan(&outboundList).Error; err != nil {
		return nil, err
	}

	return outboundList, nil
}
func (r *OutboundRepository) GetAllOutboundListComplete() ([]OutboundList, error) {
	var outboundList []OutboundList

	sql := `WITH od AS 
	 (select outbound_id, count(outbound_id) as total_item,
    sum(quantity) as qty_req
    from outbound_details od
    group by outbound_id),
   ps AS(
		SELECT outbound_id, COUNT(item_id) AS total_item,  
		SUM(quantity) AS qty_plan
		FROM outbound_pickings
		GROUP BY outbound_id
	),
	kd AS(
		SELECT outbound_id, SUM(qty) AS qty_pack
		FROM outbound_scan_details
		GROUP BY outbound_id
	)
   select a.id, a.outbound_no, a.shipment_id, a.status, a.owner_code, a.shipment_id,
            a.outbound_date, a.customer_code,
            od.total_item, od.qty_req, COALESCE(ps.qty_plan, 0) AS qty_plan,
            COALESCE(kd.qty_pack, 0) AS qty_pack,
            cs.customer_name
            from outbound_headers a
            left join od on a.id = od.outbound_id
            LEFT JOIN ps ON a.id = ps.outbound_id
            LEFT JOIN kd ON a.id = kd.outbound_id
            LEFT JOIN customers cs ON a.customer_code = cs.customer_code
			WHERE a.status = 'complete'
			order by a.id desc`

	if err := r.db.Raw(sql).Scan(&outboundList).Error; err != nil {
		return nil, err
	}

	return outboundList, nil
}

func (r *OutboundRepository) GetAllOutboundListOutboundHandling() ([]OutboundList, error) {
	var outboundList []OutboundList

	sql := `WITH od AS 
	 (select outbound_id, count(outbound_id) as total_item,
    sum(quantity) as qty_req
    from outbound_details od
    group by outbound_id),
   ps AS(
		SELECT outbound_id, COUNT(item_id) AS total_item,  
		SUM(quantity) AS qty_plan
		FROM outbound_pickings
		GROUP BY outbound_id
	),
	kd AS(
		SELECT outbound_id, SUM(qty) AS qty_pack
		FROM outbound_scan_details
		GROUP BY outbound_id
	),
	hd AS (
		SELECT outbound_no,
		SUM(total_price) as total_price
		FROM outbound_detail_handlings
		GROUP BY outbound_no
	)
   select a.id, a.outbound_no, a.shipment_id, a.status, a.owner_code, a.shipment_id,
            a.outbound_date, a.customer_code,
            od.total_item, od.qty_req, COALESCE(ps.qty_plan, 0) AS qty_plan,
            COALESCE(kd.qty_pack, 0) AS qty_pack, hd.total_price,
            cs.customer_name
            from outbound_headers a
            left join od on a.id = od.outbound_id
            LEFT JOIN ps ON a.id = ps.outbound_id
            LEFT JOIN kd ON a.id = kd.outbound_id
            LEFT JOIN customers cs ON a.customer_code = cs.customer_code
			LEFT JOIN hd ON a.outbound_no = hd.outbound_no
			WHERE a.status = 'complete'
			order by a.id desc`

	if err := r.db.Raw(sql).Scan(&outboundList).Error; err != nil {
		return nil, err
	}

	return outboundList, nil
}

func (r *OutboundRepository) GetOutboundOpen() ([]OutboundList, error) {
	var outboundList []OutboundList

	sql := `with details as
		(select outbound_id, count(outbound_id) as total_line,
		sum(quantity) as total_qty_req
		from outbound_details od
		group by outbound_id)

		select a.id, a.outbound_no, a.shipment_id, a.status,
		a.outbound_date, a.customer_code, c.customer_name,
		b.total_line, b.total_qty_req
		from outbound_headers a
		inner join details b on a.id = b.outbound_id
		inner join customers c on a.customer_code = c.customer_code
		where a.status = 'open'`

	if err := r.db.Raw(sql).Scan(&outboundList).Error; err != nil {
		return nil, err
	}

	return outboundList, nil
}

func (r *OutboundRepository) GetOutboundPicking() ([]OutboundList, error) {
	var outboundList []OutboundList

	sql := `with details as
		(select outbound_id, count(outbound_id) as total_line,
		sum(quantity) as total_qty_req
		from outbound_details od
		group by outbound_id)

		select a.id, a.outbound_no, a.shipment_id, a.status,
		a.outbound_date, a.customer_code, c.customer_name,
		b.total_line, b.total_qty_req
		from outbound_headers a
		inner join details b on a.id = b.outbound_id
		inner join customers c on a.customer_code = c.customer_code
		where a.status = 'picking'`

	if err := r.db.Raw(sql).Scan(&outboundList).Error; err != nil {
		return nil, err
	}

	return outboundList, nil
}

type PaperPickingSheet struct {
	OrderType       string  `json:"order_type"`
	OutboundNo      string  `json:"outbound_no"`
	InventoryID     int     `json:"inventory_id,omitempty"` // gak ada di select, bisa dihapus kalau gak dipakai
	ItemID          int     `json:"item_id"`
	ItemCode        string  `json:"item_code"`
	Quantity        int     `json:"quantity"`
	Uom             string  `json:"uom"`
	Barcode         string  `json:"barcode"`
	ItemName        string  `json:"item_name"`
	UnitModel       string  `json:"unit_model"`
	Pallet          string  `json:"pallet"`
	Location        string  `json:"location"`
	Cbm             float64 `json:"cbm"`
	WhsCode         string  `json:"whs_code"`
	RecDate         string  `json:"rec_date"`
	OutboundDate    string  `json:"outbound_date"`
	ShipmentID      string  `json:"shipment_id"`
	CustomerCode    string  `json:"customer_code"`
	CustomerName    string  `json:"customer_name"`
	DelivTo         string  `json:"deliv_to"`
	DelivToName     string  `json:"deliv_to_name"`
	CustAddress     string  `json:"cust_address"`
	CustCity        string  `json:"cust_city"`
	DelivAddress    string  `json:"deliv_address"`
	DelivCity       string  `json:"deliv_city"`
	QtyKoli         int     `json:"qty_koli"`
	QtyKoliSeal     int     `json:"qty_koli_seal"`
	Remarks         string  `json:"remarks"`
	PickerName      string  `json:"picker_name"`
	PlanPickupDate  string  `json:"plan_pickup_date"`
	PlanPickupTime  string  `json:"plan_pickup_time"`
	TransporterCode string  `json:"transporter_code"`
	ProdDate        string  `json:"prod_date"`
	ExpDate         string  `json:"exp_date"`
	CaseNumber      string  `json:"case_number"`
	LotNumber       string  `json:"lot_number"`
	CartonNumber    string  `json:"carton_number"`
	SerialNumber    string  `json:"serial_number"`
	OwnerCode       string  `json:"owner_code"`
	UseCartonNumber bool    `json:"use_carton_number"`
	UseFifo         bool    `json:"use_fifo"`
	UseSerialNumber bool    `json:"use_serial_number"`
}

func (r *OutboundRepository) GetPickingSheet(outbound_id int) ([]PaperPickingSheet, error) {
	var outboundList []PaperPickingSheet

	sql := `select
        e.order_type,
        e.cust_address,
        e.cust_city,
        e.deliv_to,
        e.deliv_address,
        e.deliv_city,
        e.qty_koli,
        e.qty_koli_seal,
        e.remarks,
        e.picker_name,
        e.plan_pickup_date,
        e.plan_pickup_time,
        a.item_id, 
        a.item_code, 
        sum(a.quantity) as sum_quantity,
        uc.conversion_rate as rate,
		-- a.quantity,
        sum(a.quantity) / uc.conversion_rate as quantity,
        od.uom,
        a.pallet, a.location,
        b.barcode, b.item_name, b.cbm, 
        c.rec_date, 
        -- c.prod_date,
        c.exp_date,
		-- c.case_number,
        c.lot_number,
		-- c.carton_number,
		c.serial_number,
        c.owner_code,
        c.whs_code,
        ROUND(b.cbm * sum(a.quantity), 4) as cbm,
        b.item_name,
		b.unit_model,
        e.outbound_no, 
        e.customer_code, 
        e.outbound_date, 
        e.shipment_id,
        f.customer_name,
        g.customer_name as deliv_to_name,
        h.transporter_code,
		ips.use_carton_number,
		ips.use_fifo,
		ips.use_serial_number
        from outbound_pickings a
        inner join products b on a.item_id = b.id
        inner join outbound_details od on od.id = a.outbound_detail_id
        inner join uom_conversions uc on uc.item_code = b.item_code and uc.from_uom = od.uom AND uc.ean = b.barcode AND uc.to_uom = b.uom
        inner join inventories c on a.inventory_id = c.id
        inner join outbound_headers e on a.outbound_id = e.id
        inner join customers f on e.customer_code = f.customer_code
        inner join customers g on e.deliv_to = g.customer_code
        left join transporters h on e.transporter_code = h.transporter_code
		left join inventory_policies ips on ips.owner_code = e.owner_code
        where a.outbound_id = ?
        group by 
        e.order_type, a.location, a.pallet, a.item_id, a.item_code,
        b.barcode, b.item_name, b.cbm, b.unit_model,
        c.owner_code,
        c.rec_date, 
        -- c.prod_date,
        c.exp_date,
		-- c.case_number,
        c.lot_number,
		-- c.carton_number,
		c.serial_number,
        c.whs_code,
        e.outbound_no, e.customer_code, f.customer_name, e.outbound_date, e.shipment_id,
        e.cust_address,
        e.cust_city,
        e.deliv_to,
        e.deliv_address,
        e.deliv_city,
        e.qty_koli,
        e.qty_koli_seal,
        e.remarks,
        e.picker_name,
        e.plan_pickup_date,
        e.plan_pickup_time,
        g.customer_name,
        h.transporter_code,
        a.outbound_detail_id,
        uc.conversion_rate,
        od.uom,
		ips.use_carton_number,
		ips.use_fifo,
		ips.use_serial_number
        Order By a.outbound_detail_id ASC`

	fmt.Println("Picking Sheet Query Executed")
	if err := r.db.Debug().Raw(sql, outbound_id).Scan(&outboundList).Error; err != nil {
		return nil, err
	}

	return outboundList, nil
}

func (r *OutboundRepository) GetOutboundDetailList(outbound_id int) ([]OutboundDetailList, error) {

	var outboundDetailList []OutboundDetailList

	sql := `with cte_outbound_barcodes as (
				select outbound_id, outbound_detail_id, sum(quantity) as qty_scan 
				from outbound_barcodes
				where status = 'picked'
				group by outbound_id, outbound_detail_id
			)
			select a.id as outbound_detail_id, a.outbound_id, a.outbound_no, c.shipment_id, c.customer_code, d.customer_name,
			a.item_id, a.item_code, b.item_name, b.has_serial,
			a.quantity as qty_req, a.uom, isnull(e.qty_scan, 0) as qty_scan
			from outbound_details a
			inner join products b on a.item_id = b.id
			inner join outbound_headers c on a.outbound_id = c.id
			inner join customers d on c.customer_code = d.customer_code
			left join cte_outbound_barcodes e on a.id = e.outbound_detail_id
			where a.outbound_id = ?`

	if err := r.db.Raw(sql, outbound_id).Scan(&outboundDetailList).Error; err != nil {
		return nil, err
	}

	return outboundDetailList, nil
}

func (r *OutboundRepository) GetOutboundDetailItem(outbound_id int, outbound_detail_id int) (OutboundDetailList, error) {

	var outboundDetailList OutboundDetailList

	sql := `with cte_outbound_barcodes as (
				select outbound_id, outbound_detail_id, sum(quantity) as qty_scan 
				from outbound_barcodes
				where status = 'picked'
				group by outbound_id, outbound_detail_id
			)
			select a.id as outbound_detail_id, a.outbound_id, a.outbound_no, c.shipment_id, c.customer_code, d.customer_name,
			a.item_id, a.item_code, b.item_name, b.has_serial, a.whs_code,
			a.quantity as qty_req, a.uom, isnull(e.qty_scan, 0) as qty_scan
			from outbound_details a
			inner join products b on a.item_id = b.id
			inner join outbound_headers c on a.outbound_id = c.id
			inner join customers d on c.customer_code = d.customer_code
			left join cte_outbound_barcodes e on a.id = e.outbound_detail_id
			where a.outbound_id = ? and a.id = ?`

	if err := r.db.Debug().Raw(sql, outbound_id, outbound_detail_id).Scan(&outboundDetailList).Error; err != nil {
		return outboundDetailList, err
	}

	return outboundDetailList, nil
}

type OutboundItem struct {
	OutboundDetailID int    `json:"outbound_detail_id"`
	OutboundID       int    `json:"outbound_id"`
	ItemID           int    `json:"item_id"`
	QtyReq           int    `json:"qty_req"`
	QtyScan          int    `json:"qty_scan"`
	Status           string `json:"status"`
	OutboundNo       string `json:"outbound_no"`
	// QtyPack          int    `json:"qty_pack"`
}

func (r *OutboundRepository) GetOutboundItemByID(outbound_id int) ([]OutboundItem, error) {

	var outboundItems []OutboundItem

	sql := `WITH od AS (
				SELECT
						a.id AS outbound_detail_id,
						a.outbound_id,
						a.item_code,
						a.item_id,
						SUM(a.quantity) AS qty_req,
						a.[status],
						a.outbound_no,
						a.barcode,
						a.uom
				FROM outbound_details a
				WHERE a.outbound_id = ?
				GROUP BY a.outbound_id, a.item_id, a.id, a.[status], 
				a.outbound_no, a.barcode, a.uom, a.item_code
			),
			kd AS (
				SELECT
						a.outbound_id,
						a.item_id,
						SUM(a.quantity) AS qty_scan,
						a.outbound_detail_id
				FROM outbound_barcodes a
				WHERE a.outbound_id = ?
				GROUP BY a.outbound_id, a.item_id, a.outbound_detail_id
			),
			odp AS
				(SELECT
					od.outbound_detail_id,
					od.outbound_id,
					od.item_code,
					od.barcode,
					od.uom,
					od.item_id,
					od.qty_req,
					kd.qty_scan,
					od.status,
					od.outbound_no
				FROM od
				LEFT JOIN kd
					ON od.outbound_id = kd.outbound_id
					AND od.item_id = kd.item_id
					AND od.outbound_detail_id = kd.outbound_detail_id
				WHERE od.outbound_id = ?)
			select 
			odp.outbound_detail_id,
			odp.outbound_id,
			odp.item_code,
			odp.barcode,
			odp.uom,
			odp.qty_req,
			ROUND(odp.qty_scan / oc.conversion_rate, 3) AS qty_scan,
			odp.status,
			odp.outbound_no
			from odp
			left join uom_conversions oc ON oc.item_code = odp.item_code and oc.ean = odp.barcode and odp.uom = oc.from_uom
			where odp.outbound_id = ?
			`

	// 	sql := `WITH od AS (
	//     SELECT
	//             id AS outbound_detail_id,
	//             outbound_id,
	//             item_id,
	//             SUM(quantity) AS qty_req,
	//             -- SUM(scan_qty) AS scan_qty,
	//             status,
	//             outbound_no
	//     FROM outbound_details
	//     GROUP BY outbound_id, item_id, id, status, outbound_no
	// ),
	// kd AS (
	//     SELECT
	//             outbound_id,
	//             item_id,
	//             SUM(quantity) AS qty_scan,
	//             outbound_detail_id
	//     FROM outbound_barcodes
	//     GROUP BY outbound_id, item_id, outbound_detail_id
	// )
	// SELECT
	//     od.outbound_detail_id,
	//     od.outbound_id,
	//     od.item_id,
	//     od.qty_req,
	//     kd.qty_scan,
	//     od.status,
	//     od.outbound_no
	//     -- kd.qty_pack
	// FROM od
	// LEFT JOIN kd
	//     ON od.outbound_id = kd.outbound_id
	//     AND od.item_id = kd.item_id
	//     AND od.outbound_detail_id = kd.outbound_detail_id
	// WHERE od.outbound_id = ?`

	if err := r.db.Debug().Raw(sql, outbound_id, outbound_id, outbound_id, outbound_id).Scan(&outboundItems).Error; err != nil {
		return nil, err
	}

	return outboundItems, nil

}

type PickingItem struct {
	OutboundNo  string `json:"outbound_no"`
	InventoryID int    `json:"inventory_id,omitempty"` // gak ada di select, bisa dihapus kalau gak dipakai
	ItemID      int    `json:"item_id"`
	ItemCode    string `json:"item_code"`
	Quantity    int    `json:"quantity"`
	Barcode     string `json:"barcode"`
	ItemName    string `json:"item_name"`
	Pallet      string `json:"pallet"`
}

func (r *OutboundRepository) CheckPickingItem(outbound_id int, barcode string) ([]PickingItem, error) {
	var outboundList []PickingItem

	sql := `select
	e.cust_address,
	e.cust_city,
	e.deliv_to,
	e.deliv_address,
	e.deliv_city,
	e.qty_koli,
	e.qty_koli_seal,
	e.remarks,
	e.picker_name,
	e.plan_pickup_date,
	e.plan_pickup_time,
	a.item_id, 
	a.item_code, 
	sum(a.quantity) as quantity, 
	a.pallet, a.location,
	b.barcode, b.item_name, b.cbm, 
	c.rec_date, 
	c.whs_code,
	b.cbm,
	b.item_name,
	e.outbound_no, 
	e.customer_code, 
	e.outbound_date, 
	e.shipment_id,
	f.customer_name,
	g.customer_name as deliv_to_name,
	h.transporter_code
	from outbound_pickings a
	inner join products b on a.item_id = b.id
	inner join inventories c on a.inventory_id = c.id
	inner join outbound_headers e on a.outbound_id = e.id
	inner join customers f on e.customer_code = f.customer_code
	inner join customers g on e.deliv_to = g.customer_code
	left join transporters h on e.transporter_code = h.transporter_code
	where a.outbound_id = ?
	group by a.location, a.pallet, a.item_id, a.item_code,
	b.barcode, b.item_name, b.cbm, c.rec_date, c.whs_code,
	e.outbound_no, e.customer_code, f.customer_name, e.outbound_date, e.shipment_id,
	e.cust_address,
	e.cust_city,
	e.deliv_to,
	e.deliv_address,
	e.deliv_city,
	e.qty_koli,
	e.qty_koli_seal,
	e.remarks,
	e.picker_name,
	e.plan_pickup_date,
	e.plan_pickup_time,
	g.customer_name,
	h.transporter_code
	Order By a.[location] ASC`

	if err := r.db.Debug().Raw(sql, outbound_id).Scan(&outboundList).Error; err != nil {
		return nil, err
	}

	return outboundList, nil
}

type PackingSummary struct {
	ID               int       `json:"id"`
	CreatedAt        time.Time `json:"created_at"`
	PackingNo        string    `json:"packing_no"`
	TotItem          int       `json:"tot_item"`
	TotQty           int       `json:"tot_qty"`
	TotalContainer   int       `json:"total_container"`
	OutboundNo       string    `json:"outbound_no"`
	OutboundID       int       `json:"outbound_id"`
	ShipmentID       string    `json:"shipment_id"`
	CustomerCode     string    `json:"customer_code"`
	CustAddress      string    `json:"cust_address"`
	CustCity         string    `json:"cust_city"`
	DelivTo          string    `json:"deliv_to"`
	DelivAddress     string    `json:"deliv_address"`
	DelivCity        string    `json:"deliv_city"`
	CustomerName     string    `json:"customer_name"`
	CustomerDelivery string    `json:"customer_delivery"`
}

func (r *OutboundRepository) GetPackingSummary() ([]PackingSummary, error) {
	var result []PackingSummary

	sql := `WITH ob AS (
			SELECT COUNT(DISTINCT item_id) as tot_item, sum(quantity) as tot_qty, outbound_no, outbound_id, 
			COUNT(distinct pack_ctn_no) AS total_container,
			packing_id, packing_no
			FROM outbound_barcodes
			WHERE packing_id <> 0
			GROUP BY outbound_id, outbound_no, packing_id, packing_no
		)

		SELECT op.id, op.created_at, op.packing_no, ob.tot_item, ob.tot_qty, ob.outbound_no, ob.outbound_id,
		oh.customer_code, oh.cust_address, oh.cust_city,oh.shipment_id,
		oh.deliv_to, oh.deliv_address, oh.deliv_city, cs.customer_name, cd.customer_name as customer_delivery,
		ob.total_container
		FROM 
		outbound_packings op
		LEFT JOIN ob on op.id = ob.packing_id
		LEFT JOIN outbound_headers oh on ob.outbound_id = oh.id
		LEFT JOIN customers cs on oh.customer_code = cs.customer_code
		LEFT JOIN customers cd on cd.customer_code = oh.deliv_to
		ORDER BY op.created_at DESC
	`

	if err := r.db.Debug().Raw(sql).Scan(&result).Error; err != nil {
		return nil, err
	}

	return result, nil
}

type PackingItem struct {
	PackingNo       string    `json:"packing_no"`
	PackingDate     time.Time `json:"packing_date"`
	CustAddress     string    `json:"cust_address"`
	CustCity        string    `json:"cust_city"`
	DelivTo         string    `json:"deliv_to"`
	DelivAddress    string    `json:"deliv_address"`
	DelivCity       string    `json:"deliv_city"`
	QtyKoli         int       `json:"qty_koli"`
	QtyKoliSeal     int       `json:"qty_koli_seal"`
	Remarks         string    `json:"remarks"`
	PickerName      string    `json:"picker_name"`
	PlanPickupDate  string    `json:"plan_pickup_date"`
	PlanPickupTime  string    `json:"plan_pickup_time"`
	ItemID          int       `json:"item_id"`
	ItemCode        string    `json:"item_code"`
	Quantity        int       `json:"quantity"`
	Barcode         string    `json:"barcode"`
	ItemName        string    `json:"item_name"`
	CBM             float64   `json:"cbm"`
	SerialNumber    string    `json:"serial_number"`
	OutboundNo      string    `json:"outbound_no"`
	CustomerCode    string    `json:"customer_code"`
	OutboundDate    string    `json:"outbound_date"`
	ShipmentID      string    `json:"shipment_id"`
	CustomerName    string    `json:"customer_name"`
	DelivToName     string    `json:"deliv_to_name"`
	TransporterCode string    `json:"transporter_code"`
	UomScan         string    `json:"uom_scan"`
	QtyScan         int       `json:"qty_scan"`
	BarcodeScan     string    `json:"barcode_scan"`
	PackCtnNo       string    `json:"pack_ctn_no"`
	UserDef1        string    `json:"user_def1"`
	CtnLength       float64   `json:"ctn_length"`
	CtnWidth        float64   `json:"ctn_width"`
	CtnHeight       float64   `json:"ctn_height"`
	CtnMaxWeight    float64   `json:"ctn_max_weight"`
	CtnTareWeight   float64   `json:"ctn_tare_weight"`
	CtnVolume       float64   `json:"ctn_volume"`
	SerialRemarks   string    `json:"serial_remarks"`
}

func (r *OutboundRepository) GetPackingItemsList(outboundID int, packingNo string) ([]PackingItem, error) {
	var result []PackingItem

	sql := `
		 SELECT         
				a.packing_no,
                c.created_at as packing_date,
                e.cust_address,
                e.cust_city,
                e.deliv_to,
                e.deliv_address,
                e.deliv_city,
                e.qty_koli,
                e.qty_koli_seal,
                e.remarks,
                e.picker_name,
                e.plan_pickup_date,
                e.plan_pickup_time,
                a.item_id,
                a.item_code,
                sum(a.quantity) as quantity,
				a.pack_ctn_no,
                b.barcode,
                b.item_name,
                e.outbound_no,
                e.customer_code,
                e.outbound_date,
                e.shipment_id,
                f.customer_name,
                g.customer_name as deliv_to_name,
                h.transporter_code,
				a.uom_scan,
				SUM(a.qty_data_scan) as qty_scan,
				a.barcode_data_scan as barcode_scan,
				a.ctn_length,
				a.ctn_width,
				a.ctn_height
        FROM outbound_barcodes a
        INNER JOIN products b ON a.item_id = b.id
        INNER JOIN outbound_packings c ON a.packing_id = c.id
        INNER JOIN outbound_headers e ON a.outbound_id = e.id
        INNER JOIN customers f ON e.customer_code = f.customer_code
        INNER JOIN customers g ON e.deliv_to = g.customer_code
        LEFT JOIN transporters h ON e.transporter_code = h.transporter_code
        WHERE a.outbound_id = ? AND a.packing_no = ?
        GROUP BY
                a.item_id,
                a.item_code,
                b.barcode,
                b.item_name,
                b.cbm,
                e.outbound_no,
                e.customer_code,
                f.customer_name,
                e.outbound_date,
                e.shipment_id,
                e.cust_address,
                e.cust_city,
                e.deliv_to,
                e.deliv_address,
                e.deliv_city,
                e.qty_koli,
                e.qty_koli_seal,
                e.remarks,
                e.picker_name,
                e.plan_pickup_date,
                e.plan_pickup_time,
                g.customer_name,
                h.transporter_code,
                a.packing_no,
                c.created_at,
				a.uom_scan,
				a.barcode_data_scan,
				a.pack_ctn_no,
				a.ctn_length,
				a.ctn_width,
				a.ctn_height
		ORDER BY CAST(a.pack_ctn_no AS INT) ASC
	`

	// if err := r.db.Debug().Raw(sql, outboundID, packingNo).Scan(&result).Error; err != nil {
	// 	return nil, err
	// }

	if err := r.db.Debug().Raw(sql, outboundID, packingNo).Scan(&result).Error; err != nil {
		return nil, err
	}

	if len(result) == 0 {
		return []PackingItem{}, nil
	}

	// Ambil semua serial number untuk outbound ini, join ke outbound_details buat dapat item_code
	type serialRow struct {
		ItemCode     string
		SerialNumber string
	}
	var serialRows []serialRow
	if err := r.db.Table("outbound_serials os").
		Select("od.item_code as item_code, os.serial_number as serial_number").
		Joins("INNER JOIN outbound_details od ON od.id = os.outbound_detail_id").
		Where("os.outbound_id = ?", outboundID).
		Scan(&serialRows).Error; err != nil {
		return nil, err
	}

	// Group serial by item_code
	serialsByItem := make(map[string][]string)
	for _, s := range serialRows {
		if s.SerialNumber == "" {
			continue
		}
		serialsByItem[s.ItemCode] = append(serialsByItem[s.ItemCode], s.SerialNumber)
	}

	// Attach ke tiap row hasil query utama
	for i := range result {
		if sn, ok := serialsByItem[result[i].ItemCode]; ok {
			result[i].SerialRemarks = strings.Join(sn, ", ")
		}
	}

	return result, nil
}

type OutboundSummary struct {
	ID              int    `json:"id"`
	OutboundNo      string `json:"outbound_no"`
	ShipmentID      string `json:"shipment_id"`
	OutboundDate    string `json:"outbound_date"`
	CustomerCode    string `json:"customer_code"`
	CustomerName    string `json:"customer_name"`
	CustomerAddress string `json:"customer_address"`
	CustomerCity    string `json:"customer_city"`
	DelivTo         string `json:"deliv_to"`
	DelivToName     string `json:"deliv_to_name"`
	DelivAddress    string `json:"deliv_address"`
	DelivCity       string `json:"deliv_city"`
	TransporterCode string `json:"transporter_code"`
	TransporterName string `json:"transporter_name"`
}

func (r *OutboundRepository) GetOutboundSummary(outboundNo string) (OutboundSummary, error) {
	var result OutboundSummary

	sql := `SELECT 
		oh.id,
		oh.outbound_no, 
		oh.shipment_id,
		oh.outbound_date,
		oh.customer_code,
		cs.customer_name,
		cs.cust_addr1 as customer_address,
		cs.cust_city as customer_city,
		oh.deliv_to,
		cd.customer_name as deliv_to_name,
		cd.cust_addr1 as deliv_address,
		cd.cust_city as deliv_city,
		oh.transporter_code,
		tr.transporter_name
		FROM outbound_headers oh
		LEFT JOIN customers cs ON oh.customer_code = cs.customer_code
		LEFT JOIN customers cd ON oh.deliv_to = cd.customer_code
		LEFT JOIN transporters tr ON oh.transporter_code = tr.transporter_code
		WHERE oh.outbound_no = ?`

	if err := r.db.Debug().Raw(sql, outboundNo).Scan(&result).Error; err != nil {
		return result, err
	}

	return result, nil
}

type SerialNumberList struct {
	ID           int    `json:"id"`
	ItemCode     string `json:"item_code"`
	ItemName     string `json:"item_name"`
	Barcode      string `json:"barcode"`
	Category     string `json:"category"`
	SerialNumber string `json:"serial_number"`
	HasSerial    string `json:"has_serial"`
}

func (r *OutboundRepository) GetOutboundSerialNumber(outboundID int) ([]SerialNumberList, error) {
	var result []SerialNumberList

	sql := `select 
	ob.id,
	ob.item_code,
	p.item_name,
	p.category,
	p.barcode,
	ob.serial_number,
	p.has_serial
	from outbound_barcodes ob
	left join products p on ob.item_code = p.item_code
	where ob.outbound_id = ?
	AND p.has_serial = 'Y'`

	if err := r.db.Debug().Raw(sql, outboundID).Scan(&result).Error; err != nil {
		return result, err
	}

	if len(result) == 0 {
		result = []SerialNumberList{}
	}

	return result, nil
}

type VasCalculate struct {
	OutboundID   int     `json:"outbound_id"`
	OutboundNo   string  `json:"outbound_no"`
	OutboundDate string  `json:"outbound_date"`
	MainVasName  string  `json:"main_vas_name"`
	IsKoli       bool    `json:"is_koli"`
	DefaultPrice float64 `json:"default_price"`
	QtyItem      int     `json:"qty_item"`
	VasKoli      int     `json:"vas_koli"`
	TotalPrice   float64 `json:"total_price"`
}

type OutboundVasSum struct {
	OutboundID   int     `json:"outbound_id"`
	OutboundDate string  `json:"outbound_date"`
	OutboundNo   string  `json:"outbound_no"`
	KoliVas      int     `json:"koli_vas"`
	TotalPrice   float64 `json:"total_price"`
	ShipmentID   string  `json:"shipment_id"`
	DelivTo      string  `json:"deliv_to"`
	DelivToName  string  `json:"deliv_to_name"`
	DelivCity    string  `json:"deliv_city"`
}

func (r *OutboundRepository) GetOutboundVasSum() ([]OutboundVasSum, error) {
	var result []OutboundVasSum

	sql := `WITH ov AS
(SELECT ob.outbound_id, ob.outbound_date,
	ob.outbound_no, 
	qty_koli as koli_vas,
	sum(total_price) as total_price
	FROM 
	outbound_vas ob
	group by
	ob.outbound_date,
	ob.outbound_id,  
	ob.outbound_no,
	ob.qty_koli)
select 
ov.outbound_id,
ov.outbound_date,
ov.outbound_no,
ov.koli_vas,
ov.total_price,
od.shipment_id,
od.deliv_to,
od.deliv_to_name,
od.deliv_city
from ov
inner join order_details od ON ov.outbound_id = od.outbound_id
order by ov.outbound_id desc
`

	if err := r.db.Debug().Raw(sql).Scan(&result).Error; err != nil {
		return result, err
	}

	if len(result) == 0 {
		result = []OutboundVasSum{}
	}

	return result, nil
}

func (r *OutboundRepository) ValidateSerialNumber(item_code string, serial_number string, outbound_id int) (bool, error) {

	// check if serial number has been scanned
	var outboundBarcodes []models.OutboundBarcode
	var outboundPicking models.OutboundPicking
	var inventory models.Inventory

	if err := r.db.First(&outboundPicking, "outbound_id = ? AND item_code = ?", outbound_id, item_code).Error; err != nil {
		fmt.Println("Error checking outbound picking:", err)
		return false, err
	}

	if err := r.db.First(&inventory, "item_code = ? AND id = ?", item_code, outboundPicking.InventoryID).Error; err != nil {
		fmt.Println("Error checking inventory:", err)
		return false, err
	}

	if err := r.db.Find(&outboundBarcodes, "item_code = ? AND serial_number = ?", item_code, serial_number).Error; err != nil {
		return false, err
	}

	if len(outboundBarcodes) > 0 {
		// serial number found, not valid to use and custom error
		return false, errors.New("serial number has been scanned before")
	}

	// check if serial number in inbound barcodes
	var inboundBarcode models.InboundBarcode

	if err := r.db.First(&inboundBarcode, "item_code = ? AND serial_number = ? AND inbound_id = ?", item_code, serial_number, inventory.InboundID).Error; err != nil {
		fmt.Println("Error checking inbound barcode:", err)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// serial number not found, not valid to use
			return false, errors.New("serial number not found in inbound records")
		}
		return false, err
	}

	return true, nil
}

func (r *OutboundRepository) InsertIntoOutboundBarcodeFromOutboundPicking(
	tx *gorm.DB,
	ctx *fiber.Ctx,
	outboundID uint,
) error {

	uidFloat, ok := ctx.Locals("userID").(float64)
	if !ok {
		return errors.New("invalid user id")
	}
	userID := uint(uidFloat)

	now := time.Now()

	if err := tx.
		Where("outbound_id = ?", outboundID).
		Delete(&models.OutboundBarcode{}).Error; err != nil {
		return err
	}

	sql := `
	INSERT INTO outbound_barcodes (
		picking_sheet_id,
		outbound_id,
		outbound_no,
		outbound_detail_id,
		item_id,
		item_code,
		quantity,
		uom,
		barcode,
		serial_number,
		location_scan,
		inventory_id,
		created_by,
		created_at,
		updated_at
	)
	SELECT
		op.id as picking_sheet_id,
		op.outbound_id,
		op.outbound_no,
		op.outbound_detail_id,
		op.item_id,
		op.item_code,
		op.quantity,
		op.uom,
		op.barcode,
		op.barcode as serial_number,
		op.location as location_scan,
		op.inventory_id,
		?,
		?,
		?
	FROM outbound_pickings op
	WHERE op.outbound_id = ?
	`

	return tx.Exec(sql, userID, now, now, outboundID).Error
}

type OutboundBarcodeSumByOutboundID struct {
	OutboundDetailID int     `json:"outbound_detail_id"`
	ItemID           int     `json:"item_id"`
	ItemCode         string  `json:"item_code"`
	QtyScan          float64 `json:"scan_qty"`
}

func (r *OutboundRepository) GetOutboundBarcodeByOutboundID(outboundID uint) ([]OutboundBarcodeSumByOutboundID, error) {
	sql := `SELECT
		outbound_detail_id, 
		item_id, 
		item_code, 
		SUM(qty_data_scan) as qty_scan
		FROM outbound_barcodes
		where outbound_id = ?
		GROUP BY
		outbound_detail_id, 
		item_id, 
		item_code`

	var result []OutboundBarcodeSumByOutboundID

	if err := r.db.Debug().Raw(sql, outboundID).Scan(&result).Error; err != nil {
		return result, err
	}

	if len(result) == 0 {
		result = []OutboundBarcodeSumByOutboundID{}
	}

	return result, nil
}

// OutboundFilterParams adalah parameter filter untuk GetOutboundListWithFilter
type OutboundFilterParams struct {
	StartDate  string   // format: yyyy-MM-dd
	EndDate    string   // format: yyyy-MM-dd
	Search     string   // search outbound_no, shipment_id, customer_name, order_no
	SearchItem string   // search item_code, barcode, item_name di outbound_details + products
	Statuses   []string // filter by status: open, picking, packing, completed, cancel
	OrderTypes []string // filter by order_type: B2B - Consignment, B2B - Normal
	Owners     []string // filter by owner: owner1, owner2
}

func (r *OutboundRepository) GetOutboundListWithFilter(params OutboundFilterParams) ([]OutboundList, error) {
	var outboundList []OutboundList
	var args []interface{}

	startDate := "DATEADD(day, -7, CAST(GETDATE() AS DATE))"
	endDate := "DATEADD(day, 1, CAST(GETDATE() AS DATE))"
	if params.StartDate != "" {
		startDate = "?"
		args = append(args, params.StartDate)
	}
	if params.EndDate != "" {
		endDate = "?"
		args = append(args, params.EndDate)
	}

	// Urutan kondisi harus sama dengan urutan parameter di args.
	where := []string{
		"a.deleted_at IS NULL",
		"a.outbound_date >= " + startDate,
		"a.outbound_date < " + endDate,
	}

	// Hanya dipanggil untuk daftar yang tidak kosong.
	placeholders := func(n int) string {
		return "?" + strings.Repeat(", ?", n-1)
	}

	if n := len(params.Statuses); n > 0 {
		where = append(where, "a.status IN ("+placeholders(n)+")")
		for _, status := range params.Statuses {
			args = append(args, status)
		}
	}
	if n := len(params.OrderTypes); n > 0 {
		where = append(where, "a.order_type IN ("+placeholders(n)+")")
		for _, orderType := range params.OrderTypes {
			args = append(args, orderType)
		}
	}
	if n := len(params.Owners); n > 0 {
		where = append(where, "a.owner_code IN ("+placeholders(n)+")")
		for _, owner := range params.Owners {
			args = append(args, owner)
		}
	}

	if search := strings.TrimSpace(params.Search); search != "" {
		// EXISTS menjaga satu baris per header di #base.
		where = append(where, `(
			a.outbound_no LIKE ?
			OR a.shipment_id LIKE ?
			OR a.customer_code LIKE ?
			OR EXISTS (
				SELECT 1
				FROM customers c
				WHERE c.customer_code = a.customer_code
				  AND c.customer_name LIKE ?
			)
			OR EXISTS (
				SELECT 1
				FROM order_details ods
				WHERE ods.outbound_id = a.id
				  AND ods.order_no LIKE ?
			)
		)`)
		like := "%" + search + "%"
		args = append(args, like, like, like, like, like)
	}

	if searchItem := strings.TrimSpace(params.SearchItem); searchItem != "" {
		where = append(where, `EXISTS (
			SELECT 1
			FROM outbound_details od_s
			INNER JOIN products p_s ON p_s.id = od_s.item_id
			WHERE od_s.outbound_id = a.id
			  AND (
				od_s.item_code LIKE ?
				OR od_s.barcode LIKE ?
				OR p_s.item_name LIKE ?
			  )
		)`)
		like := "%" + searchItem + "%"
		args = append(args, like, like, like)
	}

	// Jalankan seluruh batch dalam satu pemanggilan Raw agar #base
	// dibuat, digunakan, dan dihapus pada koneksi SQL Server yang sama.
	query := `
	SET NOCOUNT ON;
	DROP TABLE IF EXISTS #base;

	SELECT
		a.id,
		a.outbound_no,
		a.shipment_id,
		a.status,
		a.owner_code,
		a.outbound_date,
		a.order_type,
		a.customer_code,
		a.deliv_to,
		a.qty_koli,
		a.[source],
		a.shipping_provider
	INTO #base
	FROM outbound_headers a
	WHERE ` + strings.Join(where, "\n\t  AND ") + `
	OPTION (RECOMPILE);

	CREATE UNIQUE CLUSTERED INDEX IX_base_id ON #base (id);

	;WITH od AS (
		SELECT
			d.outbound_id,
			COUNT(*) AS total_item,
			SUM(p.cbm) AS total_cbm,
			SUM(d.quantity) AS qty_req
		FROM #base b
		INNER JOIN outbound_details d ON d.outbound_id = b.id
		INNER JOIN products p ON p.id = d.item_id
		GROUP BY d.outbound_id
	),
	ps AS (
		SELECT
			p.outbound_id,
			SUM(p.qty_display) AS qty_plan
		FROM #base b
		INNER JOIN outbound_pickings p ON p.outbound_id = b.id
		GROUP BY p.outbound_id
	),
	kd AS (
		SELECT
			bc.outbound_id,
			SUM(bc.quantity / NULLIF(uc.conversion_rate, 0)) AS qty_pack
		FROM #base b
		INNER JOIN outbound_barcodes bc ON bc.outbound_id = b.id
		INNER JOIN outbound_details d ON d.id = bc.outbound_detail_id
		INNER JOIN uom_conversions uc
			ON uc.item_code = bc.item_code
			AND uc.from_uom = d.uom
		GROUP BY bc.outbound_id
	),
	ord AS (
		SELECT
			d.outbound_id,
			STRING_AGG(d.order_no, ', ') AS order_no,
			STRING_AGG(h.status, ', ') AS status
		FROM #base b
		INNER JOIN order_details d ON d.outbound_id = b.id
		INNER JOIN order_headers h ON h.id = d.order_id
		GROUP BY d.outbound_id
	)
	SELECT
		a.id,
		a.outbound_no,
		a.shipment_id,
		a.status,
		a.owner_code,
		a.outbound_date,
		a.order_type,
		ord.order_no,
		ord.status AS delivery_status,
		a.customer_code,
		od.total_item,
		od.qty_req,
		COALESCE(ps.qty_plan, 0) AS qty_plan,
		COALESCE(kd.qty_pack, 0) AS qty_pack,
		cs.customer_name,
		a.deliv_to,
		cd.customer_name AS deliv_to_name,
		cd.cust_addr1 AS deliv_address,
		cd.cust_city AS deliv_city,
		a.qty_koli,
		od.total_cbm,
		a.[source],
		ipc.require_picking_scan,
		ipc.require_packing_scan,
		a.shipping_provider
	FROM #base a
	LEFT JOIN od ON od.outbound_id = a.id
	LEFT JOIN ps ON ps.outbound_id = a.id
	LEFT JOIN kd ON kd.outbound_id = a.id
	LEFT JOIN ord ON ord.outbound_id = a.id
	LEFT JOIN customers cs ON cs.customer_code = a.customer_code
	LEFT JOIN customers cd ON cd.customer_code = a.deliv_to
	LEFT JOIN inventory_policies ipc ON ipc.owner_code = a.owner_code
	ORDER BY a.id DESC
	OPTION (RECOMPILE);

	DROP TABLE IF EXISTS #base;
	`

	if err := r.db.Raw(query, args...).Scan(&outboundList).Error; err != nil {
		return nil, err
	}
	return outboundList, nil
}

// func (r *OutboundRepository) GetOutboundListWithFilter(params OutboundFilterParams) ([]OutboundList, error) {
// 	var outboundList []OutboundList
// 	var args []interface{}

// 	// Date range
// 	startDate := "DATEADD(day, -7, CAST(GETDATE() AS DATE))"
// 	endDate := "CAST(GETDATE() AS DATE)"
// 	if params.StartDate != "" {
// 		startDate = "?"
// 		args = append(args, params.StartDate)
// 	}
// 	if params.EndDate != "" {
// 		endDate = "?"
// 		args = append(args, params.EndDate)
// 	}

// 	// Status filter
// 	statusWhere := ""
// 	if len(params.Statuses) > 0 {
// 		placeholders := make([]string, len(params.Statuses))
// 		for i, s := range params.Statuses {
// 			placeholders[i] = "?"
// 			args = append(args, s)
// 		}
// 		statusWhere = "AND status IN (" + strings.Join(placeholders, ", ") + ")"
// 	}

// 	// Order Type filter
// 	orderTypeWhere := ""
// 	if len(params.OrderTypes) > 0 {
// 		placeholders := make([]string, len(params.OrderTypes))
// 		for i, s := range params.OrderTypes {
// 			placeholders[i] = "?"
// 			args = append(args, s)
// 		}
// 		orderTypeWhere = "AND order_type IN (" + strings.Join(placeholders, ", ") + ")"
// 	}

// 	// Header search (HARUS di-append sebelum ownerWhere, karena di teks SQL
// 	// baseSearch muncul duluan baru ownerWhere)
// 	baseSearch := ""
// 	if params.Search != "" {
// 		baseSearch = "AND (outbound_no LIKE ? OR shipment_id LIKE ? OR customer_code LIKE ?)"
// 		like := "%" + params.Search + "%"
// 		args = append(args, like, like, like)
// 	}

// 	ownerWhere := ""
// 	if len(params.Owners) > 0 {
// 		placeholders := make([]string, len(params.Owners))
// 		for i, s := range params.Owners {
// 			placeholders[i] = "?"
// 			args = append(args, s)
// 		}
// 		ownerWhere = "AND owner_code IN (" + strings.Join(placeholders, ", ") + ")"
// 	}

// 	// Item search (join + where) — sekarang cuma dipakai SEKALI di query final
// 	itemJoin := ""
// 	itemWhere := ""
// 	if params.SearchItem != "" {
// 		itemJoin = `
//         INNER JOIN outbound_details od_s ON a.id = od_s.outbound_id
//         INNER JOIN products p_s ON od_s.item_id = p_s.id`
// 		itemWhere = "AND (od_s.item_code LIKE ? OR od_s.barcode LIKE ? OR p_s.item_name LIKE ?)"
// 		like := "%" + params.SearchItem + "%"
// 		args = append(args, like, like, like)
// 	}

// 	// Outer search (customer_name, order_no)
// 	outerSearch := ""
// 	if params.Search != "" {
// 		outerSearch = "OR cs.customer_name LIKE ? OR ord.order_no LIKE ? OR cs.customer_code LIKE ?"
// 		like := "%" + params.Search + "%"
// 		args = append(args, like, like, like)
// 	}

// 	query := `
//     WITH base AS (
//         SELECT id, outbound_no, shipment_id, status, owner_code,
//                outbound_date, order_type, customer_code, deliv_to,
//                qty_koli, [source], shipping_provider
//         FROM outbound_headers
//         WHERE deleted_at IS NULL
//           AND outbound_date >= ` + startDate + `
//           AND outbound_date <= ` + endDate + `
//           ` + statusWhere + `
//           ` + orderTypeWhere + `
//           ` + baseSearch + `
// 		  ` + ownerWhere + `
// 	),
//     od AS (
//         SELECT od.outbound_id,
//             COUNT(od.outbound_id)  AS total_item,
//             SUM(p.cbm)             AS total_cbm,
//             SUM(od.quantity)       AS qty_req
//         FROM outbound_details od
//         INNER JOIN products AS p ON od.item_id = p.id
//         WHERE od.outbound_id IN (SELECT id FROM base)
//         GROUP BY od.outbound_id
//     ),
//     ps AS (
//         SELECT outbound_id,
//             COUNT(item_id)   AS total_item,
//             SUM(qty_display) AS qty_plan
//         FROM outbound_pickings
//         WHERE outbound_id IN (SELECT id FROM base)
//         GROUP BY outbound_id
//     ),
//     obc AS (
//         SELECT a.outbound_id,
//             a.quantity / c.conversion_rate AS qty_display
//         FROM outbound_barcodes a
//         INNER JOIN outbound_details b ON a.outbound_detail_id = b.id
//         INNER JOIN uom_conversions c  ON a.item_code = c.item_code AND b.uom = c.from_uom
//         WHERE a.outbound_id IN (SELECT id FROM base)
//     ),
//     kd AS (
//         SELECT outbound_id, SUM(qty_display) AS qty_pack
//         FROM obc
//         GROUP BY outbound_id
//     ),
//     ord AS (
//         SELECT a.outbound_id,
//             STRING_AGG(a.order_no, ', ') AS order_no,
// 			STRING_AGG(b.status, ', ') AS status
//         FROM order_details a
// 		INNER JOIN order_headers b ON a.order_id = b.id
//         WHERE a.outbound_id IN (SELECT id FROM base)
//         GROUP BY a.outbound_id
//     )
//     SELECT
//         a.id,
//         a.outbound_no,
//         a.shipment_id,
//         a.status,
//         a.owner_code,
//         a.outbound_date,
//         a.order_type,
//         ord.order_no,
// 		ord.status as delivery_status,
//         a.customer_code,
//         od.total_item,
//         od.qty_req,
//         COALESCE(ps.qty_plan, 0) AS qty_plan,
//         COALESCE(kd.qty_pack, 0) AS qty_pack,
//         cs.customer_name,
//         a.deliv_to,
//         cd.customer_name AS deliv_to_name,
//         cd.cust_addr1    AS deliv_address,
//         cd.cust_city     AS deliv_city,
//         a.qty_koli,
//         od.total_cbm,
//         a.[source],
//       	ipc.require_picking_scan,
// 		ipc.require_packing_scan,
// 		a.shipping_provider
//     FROM base a
//     LEFT JOIN od  ON a.id = od.outbound_id
//     LEFT JOIN ps  ON a.id = ps.outbound_id
//     LEFT JOIN kd  ON a.id = kd.outbound_id
//     LEFT JOIN customers cs ON a.customer_code = cs.customer_code
//     LEFT JOIN customers cd ON a.deliv_to = cd.customer_code
//     LEFT JOIN ord ON a.id = ord.outbound_id
// 	LEFT JOIN inventory_policies ipc ON a.owner_code = ipc.owner_code
//     ` + itemJoin + `
//     WHERE (1=1 ` + outerSearch + `)
//     ` + itemWhere + `
//     ORDER BY a.id DESC`

// 	fmt.Println("Outbound List Executed")
// 	if err := r.db.Debug().Raw(query, args...).Scan(&outboundList).Error; err != nil {
// 		return nil, err
// 	}

// 	return outboundList, nil
// }

// func (r *OutboundRepository) GetOutboundListWithFilter(params OutboundFilterParams) ([]OutboundList, error) {
// 	var outboundList []OutboundList
// 	var args []interface{}

// 	// Date range
// 	startDate := "DATEADD(day, -7, CAST(GETDATE() AS DATE))"
// 	endDate := "CAST(GETDATE() AS DATE)"
// 	if params.StartDate != "" {
// 		startDate = "?"
// 		args = append(args, params.StartDate)
// 	}
// 	if params.EndDate != "" {
// 		endDate = "?"
// 		args = append(args, params.EndDate)
// 	}

// 	// Status filter
// 	statusWhere := ""
// 	if len(params.Statuses) > 0 {
// 		placeholders := make([]string, len(params.Statuses))
// 		for i, s := range params.Statuses {
// 			placeholders[i] = "?"
// 			args = append(args, s)
// 		}
// 		statusWhere = "AND status IN (" + strings.Join(placeholders, ", ") + ")"
// 	}

// 	// Order Type filter — NEW
// 	orderTypeWhere := ""
// 	if len(params.OrderTypes) > 0 {
// 		placeholders := make([]string, len(params.OrderTypes))
// 		for i, s := range params.OrderTypes {
// 			placeholders[i] = "?"
// 			args = append(args, s)
// 		}
// 		orderTypeWhere = "AND order_type IN (" + strings.Join(placeholders, ", ") + ")"
// 	}

// 	ownerWhere := ""
// 	if len(params.Owners) > 0 {
// 		placeholders := make([]string, len(params.Owners))
// 		for i, s := range params.Owners {
// 			placeholders[i] = "?"
// 			args = append(args, s)
// 		}
// 		ownerWhere = "AND owner_code IN (" + strings.Join(placeholders, ", ") + ")"
// 	}

// 	// Header search (di base CTE)
// 	baseSearch := ""
// 	if params.Search != "" {
// 		baseSearch = "AND (outbound_no LIKE ? OR shipment_id LIKE ? OR customer_code LIKE ?)"
// 		like := "%" + params.Search + "%"
// 		args = append(args, like, like, like)
// 	}

// 	// Item search (join + where)
// 	itemJoin := ""
// 	itemWhere := ""
// 	if params.SearchItem != "" {
// 		itemJoin = `
//         INNER JOIN outbound_details od_s ON a.id = od_s.outbound_id
//         INNER JOIN products p_s ON od_s.item_id = p_s.id`
// 		itemWhere = "AND (od_s.item_code LIKE ? OR od_s.barcode LIKE ? OR p_s.item_name LIKE ?)"
// 		like := "%" + params.SearchItem + "%"
// 		args = append(args, like, like, like)
// 	}

// 	// Outer search (customer_name, order_no) — setelah join
// 	outerSearch := ""
// 	if params.Search != "" {
// 		outerSearch = "OR cs.customer_name LIKE ? OR ord.order_no LIKE ? OR cs.customer_code LIKE ?"
// 		like := "%" + params.Search + "%"
// 		args = append(args, like, like, like)
// 	}

// 	query := `
//     WITH base AS (
//         SELECT id, outbound_no, shipment_id, status, owner_code,
//                outbound_date, order_type, customer_code, deliv_to,
//                qty_koli, [source]
//         FROM outbound_headers
//         WHERE deleted_at IS NULL
//           AND outbound_date >= ` + startDate + `
//           AND outbound_date <= ` + endDate + `
//           ` + statusWhere + `
//           ` + orderTypeWhere + `
//           ` + baseSearch + `
// 		  ` + ownerWhere + `
// 	),
// 	od_s AS (
// 		SELECT od.outbound_id,
// 			COUNT(od.outbound_id)  AS total_item,
// 			SUM(p.cbm)             AS total_cbm,
// 			SUM(od.quantity)       AS qty_req
// 		FROM outbound_details od
// 		INNER JOIN products AS p ON od.item_id = p.id
// 		` + itemJoin + `
// 		WHERE od.outbound_id IN (SELECT id FROM base)
// 		  ` + itemWhere + `
// 		GROUP BY od.outbound_id
//     ),
//     od AS (
//         SELECT od.outbound_id,
//             COUNT(od.outbound_id)  AS total_item,
//             SUM(p.cbm)             AS total_cbm,
//             SUM(od.quantity)       AS qty_req
//         FROM outbound_details od
//         INNER JOIN products AS p ON od.item_id = p.id
//         WHERE od.outbound_id IN (SELECT id FROM base)
//         GROUP BY od.outbound_id
//     ),
//     ps AS (
//         SELECT outbound_id,
//             COUNT(item_id)   AS total_item,
//             SUM(qty_display) AS qty_plan
//         FROM outbound_pickings
//         WHERE outbound_id IN (SELECT id FROM base)
//         GROUP BY outbound_id
//     ),
//     obc AS (
//         SELECT a.outbound_id,
//             a.quantity / c.conversion_rate AS qty_display
//         FROM outbound_barcodes a
//         INNER JOIN outbound_details b ON a.outbound_detail_id = b.id
//         INNER JOIN uom_conversions c  ON a.item_code = c.item_code AND b.uom = c.from_uom
//         WHERE a.outbound_id IN (SELECT id FROM base)
//     ),
//     kd AS (
//         SELECT outbound_id, SUM(qty_display) AS qty_pack
//         FROM obc
//         GROUP BY outbound_id
//     ),
//     ord AS (
//         SELECT outbound_id,
//             STRING_AGG(order_no, ', ') AS order_no
//         FROM order_details
//         WHERE outbound_id IN (SELECT id FROM base)
//         GROUP BY outbound_id
//     )
//     SELECT
//         a.id,
//         a.outbound_no,
//         a.shipment_id,
//         a.status,
//         a.owner_code,
//         a.outbound_date,
//         a.order_type,
//         ord.order_no,
//         a.customer_code,
//         od.total_item,
//         od.qty_req,
//         COALESCE(ps.qty_plan, 0) AS qty_plan,
//         COALESCE(kd.qty_pack, 0) AS qty_pack,
//         cs.customer_name,
//         a.deliv_to,
//         cd.customer_name AS deliv_to_name,
//         cd.cust_addr1    AS deliv_address,
//         cd.cust_city     AS deliv_city,
//         a.qty_koli,
//         od.total_cbm,
//         a.[source]
//     FROM base a
//     LEFT JOIN od  ON a.id = od.outbound_id
//     LEFT JOIN ps  ON a.id = ps.outbound_id
//     LEFT JOIN kd  ON a.id = kd.outbound_id
//     LEFT JOIN customers cs ON a.customer_code = cs.customer_code
//     LEFT JOIN customers cd ON a.deliv_to = cd.customer_code
//     LEFT JOIN ord ON a.id = ord.outbound_id
//     ` + itemJoin + `
//     WHERE (1=1 ` + outerSearch + `)
//     ` + itemWhere + `
//     ORDER BY a.id DESC`

// 	if err := r.db.Raw(query, args...).Scan(&outboundList).Error; err != nil {
// 		return nil, err
// 	}

// 	return outboundList, nil
// }

// func (r *OutboundRepository) GetOutboundListWithFilter(params OutboundFilterParams) ([]OutboundList, error) {
// 	var outboundList []OutboundList
// 	var args []interface{}

// 	// Date range
// 	startDate := "DATEADD(day, -7, CAST(GETDATE() AS DATE))"
// 	endDate := "CAST(GETDATE() AS DATE)"
// 	if params.StartDate != "" {
// 		startDate = "?"
// 		args = append(args, params.StartDate)
// 	}
// 	if params.EndDate != "" {
// 		endDate = "?"
// 		args = append(args, params.EndDate)
// 	}

// 	// Status filter
// 	statusWhere := ""
// 	if len(params.Statuses) > 0 {
// 		placeholders := make([]string, len(params.Statuses))
// 		for i, s := range params.Statuses {
// 			placeholders[i] = "?"
// 			args = append(args, s)
// 		}
// 		statusWhere = "AND status IN (" + strings.Join(placeholders, ", ") + ")"
// 	}

// 	// Header search (di base CTE)
// 	baseSearch := ""
// 	if params.Search != "" {
// 		baseSearch = "AND (outbound_no LIKE ? OR shipment_id LIKE ? OR customer_code LIKE ?)"
// 		like := "%" + params.Search + "%"
// 		args = append(args, like, like, like)
// 	}

// 	// Item search (join + where)
// 	itemJoin := ""
// 	itemWhere := ""
// 	if params.SearchItem != "" {
// 		itemJoin = `
//         INNER JOIN outbound_details od_s ON a.id = od_s.outbound_id
//         INNER JOIN products p_s ON od_s.item_id = p_s.id`
// 		itemWhere = "AND (od_s.item_code LIKE ? OR od_s.barcode LIKE ? OR p_s.item_name LIKE ?)"
// 		like := "%" + params.SearchItem + "%"
// 		args = append(args, like, like, like)
// 	}

// 	// Outer search (customer_name, order_no) — setelah join
// 	outerSearch := ""
// 	if params.Search != "" {
// 		outerSearch = "OR cs.customer_name LIKE ? OR ord.order_no LIKE ? OR cs.customer_code LIKE ?"
// 		like := "%" + params.Search + "%"
// 		args = append(args, like, like, like)
// 	}

// 	query := `
//     WITH base AS (
//         SELECT id, outbound_no, shipment_id, status, owner_code,
//                outbound_date, order_type, customer_code, deliv_to,
//                qty_koli, [source]
//         FROM outbound_headers
//         WHERE deleted_at IS NULL
//           AND outbound_date >= ` + startDate + `
//           AND outbound_date <= ` + endDate + `
//           ` + statusWhere + `
//           ` + baseSearch + `
//     ),
//     od AS (
//         SELECT od.outbound_id,
//             COUNT(od.outbound_id)  AS total_item,
//             SUM(p.cbm)             AS total_cbm,
//             SUM(od.quantity)       AS qty_req
//         FROM outbound_details od
//         INNER JOIN products AS p ON od.item_id = p.id
//         WHERE od.outbound_id IN (SELECT id FROM base)
//         GROUP BY od.outbound_id
//     ),
//     ps AS (
//         SELECT outbound_id,
//             COUNT(item_id)   AS total_item,
//             SUM(qty_display) AS qty_plan
//         FROM outbound_pickings
//         WHERE outbound_id IN (SELECT id FROM base)
//         GROUP BY outbound_id
//     ),
//     obc AS (
//         SELECT a.outbound_id,
//             a.quantity / c.conversion_rate AS qty_display
//         FROM outbound_barcodes a
//         INNER JOIN outbound_details b ON a.outbound_detail_id = b.id
//         INNER JOIN uom_conversions c  ON a.item_code = c.item_code AND b.uom = c.from_uom
//         WHERE a.outbound_id IN (SELECT id FROM base)
//     ),
//     kd AS (
//         SELECT outbound_id, SUM(qty_display) AS qty_pack
//         FROM obc
//         GROUP BY outbound_id
//     ),
//     ord AS (
//         SELECT outbound_id,
//             STRING_AGG(order_no, ', ') AS order_no
//         FROM order_details
//         WHERE outbound_id IN (SELECT id FROM base)
//         GROUP BY outbound_id
//     )
//     SELECT
//         a.id,
//         a.outbound_no,
//         a.shipment_id,
//         a.status,
//         a.owner_code,
//         a.outbound_date,
//         a.order_type,
//         ord.order_no,
//         a.customer_code,
//         od.total_item,
//         od.qty_req,
//         COALESCE(ps.qty_plan, 0) AS qty_plan,
//         COALESCE(kd.qty_pack, 0) AS qty_pack,
//         cs.customer_name,
//         a.deliv_to,
//         cd.customer_name AS deliv_to_name,
//         cd.cust_addr1    AS deliv_address,
//         cd.cust_city     AS deliv_city,
//         a.qty_koli,
//         od.total_cbm,
//         a.[source]
//     FROM base a
//     LEFT JOIN od  ON a.id = od.outbound_id
//     LEFT JOIN ps  ON a.id = ps.outbound_id
//     LEFT JOIN kd  ON a.id = kd.outbound_id
//     LEFT JOIN customers cs ON a.customer_code = cs.customer_code
//     LEFT JOIN customers cd ON a.deliv_to = cd.customer_code
//     LEFT JOIN ord ON a.id = ord.outbound_id
//     ` + itemJoin + `
//     WHERE (1=1 ` + outerSearch + `)
//     ` + itemWhere + `
//     ORDER BY a.id DESC`

// 	if err := r.db.Raw(query, args...).Scan(&outboundList).Error; err != nil {
// 		return nil, err
// 	}

// 	return outboundList, nil
// }

// GetOutboundListWithFilter — fungsi baru, tidak menyentuh GetAllOutboundList
// func (r *OutboundRepository) GetOutboundListWithFilter(params OutboundFilterParams) ([]OutboundList, error) {
// 	var outboundList []OutboundList

// 	// Default date range: 7 hari ke belakang jika tidak diisi
// 	if params.StartDate == "" {
// 		params.StartDate = "DATEADD(day, -7, CAST(GETDATE() AS DATE))"
// 	} else {
// 		params.StartDate = fmt.Sprintf("'%s'", params.StartDate)
// 	}

// 	if params.EndDate == "" {
// 		params.EndDate = "CAST(GETDATE() AS DATE)"
// 	} else {
// 		params.EndDate = fmt.Sprintf("'%s'", params.EndDate)
// 	}

// 	// Tambahan JOIN + WHERE clause search item (join ke outbound_details + products)
// 	// Join ke base CTE (bukan outbound_headers langsung)
// 	itemJoin := ""
// 	itemWhere := ""
// 	if params.SearchItem != "" {
// 		itemJoin = `
// 		INNER JOIN outbound_details od_s ON a.id = od_s.outbound_id
// 		INNER JOIN products p_s ON od_s.item_id = p_s.id`
// 		itemWhere = fmt.Sprintf(`
// 		AND (
// 			od_s.item_code LIKE '%%%s%%'
// 			OR od_s.barcode LIKE '%%%s%%'
// 			OR p_s.item_name LIKE '%%%s%%'
// 		)`, params.SearchItem, params.SearchItem, params.SearchItem)
// 	}

// 	// Tambahan WHERE clause filter status (multi-select)
// 	statusWhere := ""
// 	if len(params.Statuses) > 0 {
// 		quoted := make([]string, len(params.Statuses))
// 		for i, s := range params.Statuses {
// 			quoted[i] = fmt.Sprintf("'%s'", s)
// 		}
// 		statusWhere = fmt.Sprintf("AND a.status IN (%s)", strings.Join(quoted, ", "))
// 	}

// 	// headerSearch: outbound_no & shipment_id bisa di-filter di CTE base (sargable).
// 	// customer_name di-filter di WHERE akhir setelah join customers.
// 	baseSearch := ""
// 	outerSearch := ""
// 	if params.Search != "" {
// 		s := params.Search
// 		baseSearch = fmt.Sprintf(`
// 		  AND (
// 		    outbound_no LIKE '%%%s%%'
// 		    OR shipment_id LIKE '%%%s%%'
// 		  )`, s, s)
// 		outerSearch = fmt.Sprintf(`
// 		  OR cs.customer_name LIKE '%%%s%%'
// 		  OR ord.order_no LIKE '%%%s%%'`, s, s)
// 	}

// 	sql := fmt.Sprintf(`
// 	-- Pre-filter header IDs dulu — semua CTE scope ke sini
// 	WITH base AS (
// 		SELECT id, outbound_no, shipment_id, status, owner_code,
// 		       outbound_date, order_type, customer_code, deliv_to,
// 		       qty_koli, [source]
// 		FROM outbound_headers
// 		WHERE deleted_at IS NULL
// 		  AND outbound_date >= %s
// 		  AND outbound_date <= %s
// 		  %s
// 		  %s
// 	),
// 	od AS (
// 		SELECT od.outbound_id,
// 			COUNT(od.outbound_id)  AS total_item,
// 			SUM(p.cbm)             AS total_cbm,
// 			SUM(od.quantity)       AS qty_req
// 		FROM outbound_details od
// 		INNER JOIN products AS p ON od.item_id = p.id
// 		WHERE od.outbound_id IN (SELECT id FROM base)
// 		GROUP BY od.outbound_id
// 	),
// 	ps AS (
// 		SELECT outbound_id,
// 			COUNT(item_id)   AS total_item,
// 			SUM(qty_display) AS qty_plan
// 		FROM outbound_pickings
// 		WHERE outbound_id IN (SELECT id FROM base)
// 		GROUP BY outbound_id
// 	),
// 	obc AS (
// 		SELECT a.outbound_id,
// 			a.quantity / c.conversion_rate AS qty_display
// 		FROM outbound_barcodes a
// 		INNER JOIN outbound_details b ON a.outbound_detail_id = b.id
// 		INNER JOIN uom_conversions c  ON a.item_code = c.item_code AND b.uom = c.from_uom
// 		WHERE a.outbound_id IN (SELECT id FROM base)
// 	),
// 	kd AS (
// 		SELECT outbound_id, SUM(qty_display) AS qty_pack
// 		FROM obc
// 		GROUP BY outbound_id
// 	),
// 	ord AS (
// 		SELECT outbound_id,
// 			STRING_AGG(order_no, ', ') AS order_no
// 		FROM order_details
// 		WHERE outbound_id IN (SELECT id FROM base)
// 		GROUP BY outbound_id
// 	)
// 	SELECT
// 		a.id,
// 		a.outbound_no,
// 		a.shipment_id,
// 		a.status,
// 		a.owner_code,
// 		a.outbound_date,
// 		a.order_type,
// 		ord.order_no,
// 		a.customer_code,
// 		od.total_item,
// 		od.qty_req,
// 		COALESCE(ps.qty_plan, 0) AS qty_plan,
// 		COALESCE(kd.qty_pack, 0) AS qty_pack,
// 		cs.customer_name,
// 		a.deliv_to,
// 		cd.customer_name AS deliv_to_name,
// 		cd.cust_addr1    AS deliv_address,
// 		cd.cust_city     AS deliv_city,
// 		a.qty_koli,
// 		od.total_cbm,
// 		a.[source]
// 	FROM base a
// 	LEFT JOIN od  ON a.id = od.outbound_id
// 	LEFT JOIN ps  ON a.id = ps.outbound_id
// 	LEFT JOIN kd  ON a.id = kd.outbound_id
// 	LEFT JOIN customers cs ON a.customer_code = cs.customer_code
// 	LEFT JOIN customers cd ON a.deliv_to = cd.customer_code
// 	LEFT JOIN ord ON a.id = ord.outbound_id
// 	%s
// 	WHERE (1=1 %s %s)
// 	%s
// 	ORDER BY a.id DESC
// 	`, params.StartDate, params.EndDate, statusWhere, baseSearch, itemJoin, outerSearch, itemWhere)

// 	if err := r.db.Raw(sql).Scan(&outboundList).Error; err != nil {
// 		return nil, err
// 	}

// 	return outboundList, nil
// }
