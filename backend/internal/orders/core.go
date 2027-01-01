// Package orders is the heart of the POS: orders, KOTs, kitchen tickets, bills, payments and shifts.
package orders

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/crew/online-pos/backend/internal/notify"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Handler struct {
	DB *pgxpool.Pool
	N  *notify.Notifier
}

func New(db *pgxpool.Pool, n *notify.Notifier) *Handler { return &Handler{DB: db, N: n} }

// dbq is satisfied by both the pool and a transaction.
type dbq interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// UserError is a mistake the user can fix; it is shown as-is with the given HTTP status.
type UserError struct {
	Status int
	Msg    string
}

func (e *UserError) Error() string { return e.Msg }

func userErr(status int, format string, a ...any) error {
	return &UserError{Status: status, Msg: fmt.Sprintf(format, a...)}
}

func asUserError(err error) (*UserError, bool) {
	var ue *UserError
	if errors.As(err, &ue) {
		return ue, true
	}
	return nil, false
}

// India business day / financial year (April to March)
var ist = time.FixedZone("IST", 5*3600+1800)

func today() string { return time.Now().In(ist).Format("2006-01-02") }

func finYear(t time.Time) string {
	t = t.In(ist)
	y := t.Year() % 100
	if t.Month() >= time.April {
		return fmt.Sprintf("%02d-%02d", y, (y+1)%100)
	}
	return fmt.Sprintf("%02d-%02d", (y+99)%100, y)
}

// ======================= views =======================

type ItemView struct {
	ID         string  `json:"id"`
	KotID      *string `json:"kot_id"`
	ItemID     string  `json:"item_id"`
	Name       string  `json:"name"`
	Qty        int     `json:"qty"`
	UnitPrice  int64   `json:"unit_price"`
	Note       string  `json:"note"`
	Status     string  `json:"status"` // active | void
	VoidReason string  `json:"void_reason,omitempty"`
	OutsideGST bool    `json:"outside_gst"`
	WeightG    *int    `json:"weight_g,omitempty"` // grams, for items sold by weight
	// Chosen size (Half / Full) and add-ons. UnitPrice ALREADY includes both (the price of one piece as billed),
	// so qty * UnitPrice stays the line total everywhere; these two are only for showing / printing.
	VariantName string    `json:"variant_name,omitempty"`
	Modifiers   []ModView `json:"modifiers,omitempty"`
}

// ModView is one add-on on an order line, copied at order time (later menu changes never alter old orders).
type ModView struct {
	Name  string `json:"name"`
	Price int64  `json:"price"`
}

type KotView struct {
	ID        string     `json:"id"`
	No        int        `json:"no"`
	Status    string     `json:"status"`
	Source    string     `json:"source"`
	CreatedAt time.Time  `json:"created_at"`
	Items     []ItemView `json:"items"`
}

type PaymentView struct {
	Method    string    `json:"method"`
	Amount    int64     `json:"amount"`
	Reference string    `json:"reference"`
	CreatedAt time.Time `json:"created_at"`
}

type BillView struct {
	ID        string `json:"id"`
	InvoiceNo string `json:"invoice_no"`
	// BillSeqNo is the separate internal operational number (set only when the restaurant's CRM
	// administrator has turned Bill Resequencing on); InvoiceNo above is the legal tax invoice number
	// and never changes. nil when resequencing is off or the bill predates turning it on.
	BillSeqNo       *int          `json:"bill_seq_no,omitempty"`
	Deleted         bool          `json:"deleted,omitempty"` // true once soft-deleted; invoice/amounts/payments below are kept exactly as issued
	DocumentType    string        `json:"document_type"`
	Status          string        `json:"status"`
	TaxMode         string        `json:"tax_mode"`
	GSTRateBP       int           `json:"gst_rate_bp"`
	PriceMode       string        `json:"price_mode"`
	ServiceChargeBP int           `json:"service_charge_bp"`
	Subtotal        int64         `json:"subtotal"`
	DiscountType    string        `json:"discount_type"`
	DiscountValue   int64         `json:"discount_value"`
	DiscountAmount  int64         `json:"discount_amount"`
	LoyaltyPoints   int64         `json:"loyalty_points"` // points redeemed on this bill
	LoyaltyAmount   int64         `json:"loyalty_amount"` // the discount they gave, paise
	ServiceCharge   int64         `json:"service_charge"`
	TaxableValue    int64         `json:"taxable_value"`
	CGST            int64         `json:"cgst"`
	SGST            int64         `json:"sgst"`
	NonGSTAmount    int64         `json:"non_gst_amount"`
	RoundOff        int64         `json:"round_off"`
	GrandTotal      int64         `json:"grand_total"`
	CreatedAt       time.Time     `json:"created_at"`
	PaidAt          *time.Time    `json:"paid_at"`
	Payments        []PaymentView `json:"payments"`
}

type OrderView struct {
	ID            string    `json:"id"`
	No            int       `json:"no"`
	Type          string    `json:"order_type"`
	Source        string    `json:"source"`
	Status        string    `json:"status"`
	TableID       *string   `json:"table_id"`
	TableName     string    `json:"table_name"`
	Label         string    `json:"label"`
	CustomerName  string    `json:"customer_name"`
	CreatedAt     time.Time `json:"created_at"`
	BillRequested bool      `json:"bill_requested"`
	Kots          []KotView `json:"kots"`
	Subtotal      int64     `json:"subtotal"` // active lines, before tax and discount
	ActiveItems   int       `json:"active_items"`
	Bill          *BillView `json:"bill"`
	// CancelSlip is set only in the answer to a cancel: the app prints it (80mm) and the kitchen is told.
	CancelSlip *CancelSlip `json:"cancel_slip,omitempty"`
}

func label(orderType, tableName string, no int) string {
	switch orderType {
	case "dine_in":
		if tableName != "" {
			return "Table " + tableName
		}
		return fmt.Sprintf("Dine-in #%d", no)
	case "takeaway":
		return fmt.Sprintf("Takeaway #%d", no)
	default:
		return fmt.Sprintf("Delivery #%d", no)
	}
}

// loadOrder reads an order with its KOTs, lines and live bill. It checks the outlet.
func loadOrder(ctx context.Context, d dbq, outletID, orderID string) (*OrderView, error) {
	o := &OrderView{Kots: []KotView{}}
	var tableName string
	err := d.QueryRow(ctx, `
		SELECT o.id::text, o.order_no, o.order_type, o.source, o.status, o.table_id::text, COALESCE(t.name,''),
		       COALESCE(o.customer_name,''), o.created_at, o.bill_requested_at IS NOT NULL
		FROM pos.orders o LEFT JOIN catalog.dining_tables t ON t.id=o.table_id
		WHERE o.id=$1::bigint AND o.outlet_id=$2::bigint`, orderID, outletID).
		Scan(&o.ID, &o.No, &o.Type, &o.Source, &o.Status, &o.TableID, &tableName, &o.CustomerName, &o.CreatedAt, &o.BillRequested)
	if err != nil {
		return nil, err
	}
	o.TableName = tableName
	o.Label = label(o.Type, tableName, o.No)

	krows, err := d.Query(ctx, `SELECT id::text, kot_no, status, source, created_at FROM pos.kots WHERE order_id=$1::bigint ORDER BY created_at, kot_no`, orderID)
	if err != nil {
		return nil, err
	}
	byKot := map[string]int{}
	for krows.Next() {
		var k KotView
		if err := krows.Scan(&k.ID, &k.No, &k.Status, &k.Source, &k.CreatedAt); err != nil {
			krows.Close()
			return nil, err
		}
		k.Items = []ItemView{}
		byKot[k.ID] = len(o.Kots)
		o.Kots = append(o.Kots, k)
	}
	krows.Close()

	irows, err := d.Query(ctx, `
		SELECT id::text, kot_id::text, item_id::text, name, quantity, unit_price, COALESCE(note,''), status,
		       COALESCE(void_reason,''), outside_gst, weight_g, COALESCE(variant_name,''), modifiers
		FROM pos.order_items WHERE order_id=$1::bigint ORDER BY created_at, id`, orderID)
	if err != nil {
		return nil, err
	}
	defer irows.Close()
	for irows.Next() {
		var it ItemView
		if err := irows.Scan(&it.ID, &it.KotID, &it.ItemID, &it.Name, &it.Qty, &it.UnitPrice, &it.Note, &it.Status, &it.VoidReason, &it.OutsideGST, &it.WeightG, &it.VariantName, &it.Modifiers); err != nil {
			return nil, err
		}
		if it.Status == "active" {
			o.Subtotal += it.UnitPrice * int64(it.Qty)
			o.ActiveItems++
		}
		if it.KotID != nil {
			if i, ok := byKot[*it.KotID]; ok {
				o.Kots[i].Items = append(o.Kots[i].Items, it)
			}
		}
	}
	irows.Close()

	// the order's one bill to show: its live bill if it has one, else the newest deleted one (so the
	// order still shows what was billed, clearly marked deleted, instead of silently looking unbilled).
	b, err := loadBill(ctx, d, "o.order_id::text=$1", orderID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	o.Bill = b
	return o, nil
}

// loadBill reads the non-void bill that matches the filter, preferring a live (non-deleted) one; a bill
// looked up directly by its own id (billDetail, used by GetBill) is still returned after it is
// soft-deleted: audit and "bill deleted" views must still be able to show its untouched invoice,
// amounts and payments.
func loadBill(ctx context.Context, d dbq, where string, arg string) (*BillView, error) {
	b := &BillView{Payments: []PaymentView{}}
	var dt *string
	var deletedAt *time.Time
	err := d.QueryRow(ctx, `
		SELECT o.id::text, o.invoice_no, o.bill_seq_no, o.deleted_at, o.document_type, o.status, o.tax_mode, o.gst_rate_bp, o.price_mode, o.service_charge_bp,
		       o.subtotal, o.discount_type, o.discount_value, o.discount_amount, o.loyalty_points, o.loyalty_amount, o.service_charge, o.taxable_value,
		       o.cgst, o.sgst, o.non_gst_amount, o.round_off, o.grand_total, o.created_at, o.paid_at
		FROM pos.bills o WHERE `+where+` AND o.status <> 'void'
		ORDER BY (o.deleted_at IS NULL) DESC, o.created_at DESC LIMIT 1`, arg).
		Scan(&b.ID, &b.InvoiceNo, &b.BillSeqNo, &deletedAt, &b.DocumentType, &b.Status, &b.TaxMode, &b.GSTRateBP, &b.PriceMode, &b.ServiceChargeBP,
			&b.Subtotal, &dt, &b.DiscountValue, &b.DiscountAmount, &b.LoyaltyPoints, &b.LoyaltyAmount, &b.ServiceCharge, &b.TaxableValue,
			&b.CGST, &b.SGST, &b.NonGSTAmount, &b.RoundOff, &b.GrandTotal, &b.CreatedAt, &b.PaidAt)
	if err != nil {
		return nil, err
	}
	b.Deleted = deletedAt != nil
	if dt != nil {
		b.DiscountType = *dt
	}
	prows, err := d.Query(ctx, `SELECT method, amount, COALESCE(reference,''), created_at FROM pos.payments WHERE bill_id=$1::bigint ORDER BY created_at`, b.ID)
	if err != nil {
		return nil, err
	}
	defer prows.Close()
	for prows.Next() {
		var p PaymentView
		if err := prows.Scan(&p.Method, &p.Amount, &p.Reference, &p.CreatedAt); err != nil {
			return nil, err
		}
		b.Payments = append(b.Payments, p)
	}
	return b, nil
}

// ======================= pricing =======================

type ItemReq struct {
	ItemID string `json:"item_id"`
	Qty    int    `json:"qty"`
	Note   string `json:"note"`
	// size and add-ons chosen for the line (ids from the menu; names and prices are read from the database)
	VariantID   string   `json:"variant_id"`
	ModifierIDs []string `json:"modifier_ids"`
	// items sold by weight: give EITHER the grams OR the amount in paise ("Rs 100 worth")
	WeightG int   `json:"weight_g"`
	Amount  int64 `json:"amount"`
}

type priced struct {
	Name       string
	Price      int64
	OutsideGST bool
	Available  bool
	SoldBy     string
}

// validateItems checks shape only; prices always come from the database.
func validateItems(items []ItemReq, maxLines, maxQty int) error {
	if len(items) == 0 {
		return userErr(400, "add at least one item")
	}
	if len(items) > maxLines {
		return userErr(400, "too many items in one order")
	}
	for i := range items {
		if items[i].WeightG != 0 || items[i].Amount != 0 {
			items[i].Qty = 1 // a weighed line is one line
			if (items[i].WeightG != 0 && items[i].Amount != 0) || items[i].WeightG < 0 || items[i].Amount < 0 {
				return userErr(400, "give either the weight or the amount, not both")
			}
			if items[i].WeightG != 0 && (items[i].WeightG < 10 || items[i].WeightG > 50000) {
				return userErr(400, "weight must be between 10 g and 50 kg")
			}
			if items[i].Amount != 0 && (items[i].Amount < 500 || items[i].Amount > 5_000_000) {
				return userErr(400, "amount must be between 5 and 50,000 rupees")
			}
		}
		if !isID(items[i].ItemID) || items[i].Qty < 1 || items[i].Qty > maxQty {
			return userErr(400, "invalid item or quantity")
		}
		items[i].Note = strings.TrimSpace(items[i].Note)
		if len(items[i].Note) > 120 {
			return userErr(400, "item note is too long")
		}
		if items[i].VariantID != "" && !isID(items[i].VariantID) {
			return userErr(400, "invalid size")
		}
		if len(items[i].ModifierIDs) > 20 {
			return userErr(400, "too many add-ons on one item")
		}
		for _, m := range items[i].ModifierIDs {
			if !isID(m) {
				return userErr(400, "invalid add-on")
			}
		}
	}
	return nil
}

// lineOpt is the resolved size / add-ons of one order line.
type lineOpt struct {
	Variant string
	Price   int64 // price of ONE piece incl. size and add-ons (paise); 0 when the line has no size/add-ons
	HasOpts bool
	Mods    []ModView
}

// resolveOptions checks the size and add-ons of every line against the database and returns, per line (same
// order as items), the price of one piece. A size is REQUIRED when the item has sizes; add-ons must belong to the
// item and respect each group's minimum / maximum. Prices always come from the database.
func resolveOptions(ctx context.Context, d dbq, brandID string, items []ItemReq, prices map[string]priced) ([]lineOpt, error) {
	out := make([]lineOpt, len(items))
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ItemID)
	}

	type vrow struct {
		Name  string
		Price int64
	}
	variants := map[string]map[string]vrow{} // item -> variant id -> row
	vrows, err := d.Query(ctx, `
		SELECT v.item_id::text, v.id::text, v.name, v.price FROM catalog.item_variants v
		JOIN catalog.items i ON i.id=v.item_id WHERE v.item_id::text = ANY($1) AND i.brand_id=$2::bigint AND v.is_active`, ids, brandID)
	if err != nil {
		return nil, err
	}
	for vrows.Next() {
		var item, id string
		var v vrow
		if err := vrows.Scan(&item, &id, &v.Name, &v.Price); err != nil {
			vrows.Close()
			return nil, err
		}
		if variants[item] == nil {
			variants[item] = map[string]vrow{}
		}
		variants[item][id] = v
	}
	vrows.Close()

	type grp struct {
		Name     string
		Min, Max int
	}
	type mrow struct {
		Name, Group string
		Price       int64
	}
	groups := map[string]map[string]grp{}  // item -> group id -> group
	mods := map[string]mrow{}              // modifier id -> row (only modifiers of groups attached to a requested item)
	modGroupItems := map[string][]string{} // modifier id -> items it is allowed on
	mrows, err := d.Query(ctx, `
		SELECT x.item_id::text, g.id::text, g.name, g.min_select, g.max_select, m.id::text, m.name, m.price
		FROM catalog.item_modifier_groups x
		JOIN catalog.modifier_groups g ON g.id=x.group_id AND g.brand_id=$2::bigint
		JOIN catalog.modifiers m ON m.group_id=g.id AND m.is_active
		WHERE x.item_id::text = ANY($1)`, ids, brandID)
	if err != nil {
		return nil, err
	}
	for mrows.Next() {
		var item, gid, gname, mid, mname string
		var gmin, gmax int
		var mprice int64
		if err := mrows.Scan(&item, &gid, &gname, &gmin, &gmax, &mid, &mname, &mprice); err != nil {
			mrows.Close()
			return nil, err
		}
		if groups[item] == nil {
			groups[item] = map[string]grp{}
		}
		groups[item][gid] = grp{Name: gname, Min: gmin, Max: gmax}
		mods[mid] = mrow{Name: mname, Group: gid, Price: mprice}
		modGroupItems[mid] = append(modGroupItems[mid], item)
	}
	mrows.Close()

	for i, it := range items {
		pr := prices[it.ItemID]
		o := lineOpt{Price: pr.Price}
		vs := variants[it.ItemID]
		switch {
		case len(vs) > 0:
			v, ok := vs[it.VariantID]
			if !ok {
				if it.VariantID != "" {
					return nil, userErr(400, "that size is not available for %s", pr.Name)
				}
				return nil, userErr(400, "choose a size for %s", pr.Name)
			}
			o.Variant, o.Price, o.HasOpts = v.Name, v.Price, true
		case it.VariantID != "":
			return nil, userErr(400, "%s has no sizes", pr.Name)
		}

		if pr.SoldBy == "weight" && (it.VariantID != "" || len(it.ModifierIDs) > 0) {
			return nil, userErr(400, "%s is sold by weight and has no sizes or add-ons", pr.Name)
		}
		picked := map[string]int{} // group id -> how many chosen
		seen := map[string]bool{}
		for _, mid := range it.ModifierIDs {
			m, ok := mods[mid]
			allowed := false
			for _, itm := range modGroupItems[mid] {
				if itm == it.ItemID {
					allowed = true
				}
			}
			if !ok || !allowed {
				return nil, userErr(400, "an add-on is not available for %s", pr.Name)
			}
			if seen[mid] {
				return nil, userErr(400, "the same add-on was chosen twice for %s", pr.Name)
			}
			seen[mid] = true
			picked[m.Group]++
			o.Mods = append(o.Mods, ModView{Name: m.Name, Price: m.Price})
			o.Price += m.Price
			o.HasOpts = true
		}
		for gid, g := range groups[it.ItemID] {
			if picked[gid] < g.Min {
				return nil, userErr(400, "choose %s for %s", g.Name, pr.Name)
			}
			if picked[gid] > g.Max {
				return nil, userErr(400, "too many choices in %s for %s (max %d)", g.Name, pr.Name, g.Max)
			}
		}
		out[i] = o
	}
	return out, nil
}

func isID(s string) bool { return httpx.IsID(s) }

// PriceItems loads current prices for the outlet. Unknown, inactive or sold-out items are errors.
func PriceItems(ctx context.Context, d dbq, brandID, outletID string, items []ItemReq) (map[string]priced, error) {
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ItemID)
	}
	rows, err := d.Query(ctx, `
		SELECT i.id::text, i.name, COALESCE(oi.price, i.price), i.outside_gst, COALESCE(oi.is_available,true), i.sold_by
		FROM catalog.items i LEFT JOIN catalog.outlet_items oi ON oi.item_id=i.id AND oi.outlet_id=$3::bigint
		JOIN catalog.categories c ON c.id=i.category_id AND c.is_active
		WHERE i.id::text = ANY($1) AND i.brand_id=$2::bigint AND i.is_active`, ids, brandID, outletID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]priced{}
	for rows.Next() {
		var id string
		var p priced
		if err := rows.Scan(&id, &p.Name, &p.Price, &p.OutsideGST, &p.Available, &p.SoldBy); err != nil {
			return nil, err
		}
		out[id] = p
	}
	for _, it := range items {
		p, ok := out[it.ItemID]
		if !ok {
			return nil, userErr(400, "an item is no longer on the menu")
		}
		if !p.Available {
			return nil, userErr(409, "%s is sold out", p.Name)
		}
	}
	return out, rows.Err()
}

// ======================= create a KOT (shared by staff and QR customers) =======================

type KOTParams struct {
	OutletID, BrandID string
	TableID           *string // nil for takeaway / delivery
	OrderType         string  // dine_in | takeaway | delivery
	OrderSource       string  // pos | waiter | qr   (used when a new order is created)
	KotSource         string  // staff | qr
	KotStatus         string  // new | pending_approval
	UserID            *string
	DeviceSessionID   *string
	ExistingOrderID   string // takeaway / delivery: append to this order
	AllowWeight       bool   // staff may sell by weight; customers on the QR may not
	CustomerName      string
	CustomerPhone     string
	Items             []ItemReq
}

type KOTResult struct {
	OrderID, KotID, Label string
	KotNo                 int
	ItemCount             int
	TableName             string
}

func nextCounter(ctx context.Context, tx pgx.Tx, table, outletID string) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `INSERT INTO pos.`+table+` (outlet_id, day, last) VALUES ($1::bigint, $2::date, 1)
		ON CONFLICT (outlet_id, day) DO UPDATE SET last = `+table+`.last + 1 RETURNING last`, outletID, today()).Scan(&n)
	return n, err
}

// CreateKOT adds items to the open order of the table (creating the order when needed) and creates one KOT.
func CreateKOT(ctx context.Context, tx pgx.Tx, p KOTParams) (*KOTResult, error) {
	prices, err := PriceItems(ctx, tx, p.BrandID, p.OutletID, p.Items)
	if err != nil {
		return nil, err
	}
	opts, err := resolveOptions(ctx, tx, p.BrandID, p.Items, prices)
	if err != nil {
		return nil, err
	}
	res := &KOTResult{}
	var orderID string
	var orderNo int
	var orderStatus string

	if p.TableID != nil {
		var tstatus string
		err := tx.QueryRow(ctx, `SELECT status, name FROM catalog.dining_tables WHERE id=$1::bigint AND outlet_id=$2::bigint AND is_active FOR UPDATE`,
			*p.TableID, p.OutletID).Scan(&tstatus, &res.TableName)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, userErr(404, "table not found")
		} else if err != nil {
			return nil, err
		}
		if tstatus == "blocked" {
			return nil, userErr(409, "this table is blocked")
		}
		err = tx.QueryRow(ctx, `SELECT id::text, order_no, status FROM pos.orders WHERE table_id=$1::bigint AND status IN ('open','billed') ORDER BY created_at LIMIT 1 FOR UPDATE`,
			*p.TableID).Scan(&orderID, &orderNo, &orderStatus)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	} else if p.ExistingOrderID != "" {
		err := tx.QueryRow(ctx, `SELECT id::text, order_no, status FROM pos.orders WHERE id=$1::bigint AND outlet_id=$2::bigint AND table_id IS NULL AND status IN ('open','billed') FOR UPDATE`,
			p.ExistingOrderID, p.OutletID).Scan(&orderID, &orderNo, &orderStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, userErr(404, "order not found or already closed")
		} else if err != nil {
			return nil, err
		}
	}

	if orderID == "" {
		orderNo, err = nextCounter(ctx, tx, "order_counters", p.OutletID)
		if err != nil {
			return nil, err
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO pos.orders (outlet_id, order_no, order_date, order_type, source, table_id, customer_name, customer_phone, created_by)
			VALUES ($1::bigint,$2,$3::date,$4,$5,$6::bigint,NULLIF($7,''),NULLIF($8,''),$9::bigint) RETURNING id::text`,
			p.OutletID, orderNo, today(), p.OrderType, p.OrderSource, p.TableID, p.CustomerName, p.CustomerPhone, p.UserID).Scan(&orderID)
		if err != nil {
			return nil, err
		}
	}
	res.OrderID = orderID
	res.Label = label(p.OrderType, res.TableName, orderNo)

	kotNo, err := nextCounter(ctx, tx, "kot_counters", p.OutletID)
	if err != nil {
		return nil, err
	}
	res.KotNo = kotNo
	err = tx.QueryRow(ctx, `
		INSERT INTO pos.kots (order_id, outlet_id, kot_no, kot_date, status, source, created_by, device_session_id)
		VALUES ($1::bigint,$2::bigint,$3,$4::date,$5,$6,$7::bigint,$8::bigint) RETURNING id::text`,
		orderID, p.OutletID, kotNo, today(), p.KotStatus, p.KotSource, p.UserID, p.DeviceSessionID).Scan(&res.KotID)
	if err != nil {
		return nil, err
	}
	if p.KotStatus == "served" { // direct billing: nothing to cook, so it counts as served at once
		if _, err := tx.Exec(ctx, `UPDATE pos.kots SET served_at=now() WHERE id=$1::bigint`, res.KotID); err != nil {
			return nil, err
		}
	}

	// takeaway surcharge (outlets.takeaway_extra): added to every item except those marked no_takeaway_extra
	var takeawayExtra int64
	exempt := map[string]bool{}
	if p.OrderType == "takeaway" {
		if err := tx.QueryRow(ctx, `SELECT takeaway_extra FROM core.outlets WHERE id=$1::bigint`, p.OutletID).Scan(&takeawayExtra); err != nil {
			return nil, err
		}
		if takeawayExtra > 0 {
			ids := make([]string, 0, len(p.Items))
			for _, it := range p.Items {
				ids = append(ids, it.ItemID)
			}
			erows, err := tx.Query(ctx, `SELECT id::text FROM catalog.items WHERE no_takeaway_extra AND id::text = ANY($1)`, ids)
			if err != nil {
				return nil, err
			}
			for erows.Next() {
				var id string
				if err := erows.Scan(&id); err != nil {
					erows.Close()
					return nil, err
				}
				exempt[id] = true
			}
			erows.Close()
		}
	}

	for idx, it := range p.Items {
		pr := prices[it.ItemID]
		unit, qty := pr.Price, it.Qty
		opt := opts[idx]
		if opt.HasOpts {
			unit = opt.Price // size + add-ons already included; weighed items never have options
		}
		if takeawayExtra > 0 && pr.SoldBy != "weight" && !exempt[it.ItemID] {
			unit += takeawayExtra
		}
		modsJSON := opt.Mods
		if modsJSON == nil {
			modsJSON = []ModView{}
		}
		var weight *int
		var rate *int64
		if pr.SoldBy == "weight" {
			if !p.AllowWeight {
				return nil, userErr(400, "%s is sold by weight. Please ask the staff", pr.Name)
			}
			if it.WeightG <= 0 && it.Amount <= 0 {
				return nil, userErr(400, "enter the weight or the amount for %s", pr.Name)
			}
			if pr.Price <= 0 {
				return nil, userErr(409, "%s has no price per kg", pr.Name)
			}
			g, amt := it.WeightG, it.Amount
			if g > 0 { // by weight: the price follows
				amt = (pr.Price*int64(g) + 500) / 1000
			} else { // by amount: the weight follows, the bill shows exactly the amount asked
				g = int((amt*1000 + pr.Price/2) / pr.Price)
				if g < 1 {
					g = 1
				}
			}
			r := pr.Price
			weight, rate, unit, qty = &g, &r, amt, 1
		} else if it.WeightG > 0 || it.Amount > 0 {
			return nil, userErr(400, "%s is not sold by weight", pr.Name)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO pos.order_items (order_id, kot_id, item_id, name, unit_price, quantity, outside_gst, note, added_by, created_at, weight_g, rate_per_kg, variant_name, modifiers)
			VALUES ($1::bigint,$2::bigint,$3::bigint,$4,$5,$6,$7,NULLIF($8,''),$9::bigint, clock_timestamp(), $10, $11, NULLIF($12,''), $13)`,
			orderID, res.KotID, it.ItemID, pr.Name, unit, qty, pr.OutsideGST, it.Note, p.UserID, weight, rate, opt.Variant, modsJSON); err != nil {
			return nil, err
		}
		res.ItemCount += qty
	}

	// new items re-open a billed order; the table is occupied again
	if _, err := tx.Exec(ctx, `UPDATE pos.orders SET status='open', bill_requested_at=NULL WHERE id=$1::bigint`, orderID); err != nil {
		return nil, err
	}
	if p.TableID != nil {
		if _, err := tx.Exec(ctx, `UPDATE catalog.dining_tables SET status='occupied' WHERE id=$1::bigint AND status IN ('free','bill_requested')`, *p.TableID); err != nil {
			return nil, err
		}
	}
	return res, nil
}

func audit(ctx context.Context, d dbq, brandID, outletID, userID, action, entity, entityID string, meta map[string]any) {
	_, _ = d.Exec(ctx, `INSERT INTO core.audit_logs (brand_id, outlet_id, user_id, action, entity, entity_id, meta)
		VALUES (NULLIF($1,'')::bigint, NULLIF($2,'')::bigint, NULLIF($3,'')::bigint, $4, $5, $6, $7)`,
		brandID, outletID, userID, action, entity, entityID, meta)
}
