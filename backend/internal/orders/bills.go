package orders

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/crew/online-pos/backend/internal/billing"
	"github.com/crew/online-pos/backend/internal/hooks"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/crew/online-pos/backend/internal/loyalty"
	"github.com/jackc/pgx/v5"
)

type outletInfo struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	City    string `json:"city"`
	Phone   string `json:"phone"`
	GSTIN   string `json:"gstin"`
	FSSAI   string `json:"fssai"`
	UPIID   string `json:"upi_id"`
}

// BillCustomer is the person on a bill. Points are only filled when they are a loyalty customer.
type BillCustomer struct {
	Name         string `json:"name"`
	Phone        string `json:"phone"`
	Points       int64  `json:"points"`        // balance now
	PointsEarned int64  `json:"points_earned"` // earned on this bill
	IsMember     bool   `json:"is_member"`
}

type BillDetail struct {
	Bill      *BillView  `json:"bill"`
	Outlet    outletInfo `json:"outlet"`
	OrderID   string     `json:"order_id"`
	Label     string     `json:"label"`
	TableName string     `json:"table_name"`
	OrderType string     `json:"order_type"`
	Lines     []ItemView `json:"lines"` // active lines only
	// who the bill is for (if the cashier added a customer or typed a number); used for loyalty points and WhatsApp
	Customer *BillCustomer `json:"customer,omitempty"`
	// GenerateBill only: the most discount (basis points of the bill) the signed-in user may give
	DiscountLimitBP *int `json:"discount_limit_bp,omitempty"`
}

func billDetail(ctx context.Context, d dbq, outletID, billID string) (*BillDetail, error) {
	b, err := loadBill(ctx, d, "o.id::text=$1", billID)
	if err != nil {
		return nil, err
	}
	bd := &BillDetail{Bill: b, Lines: []ItemView{}}
	var no int
	err = d.QueryRow(ctx, `
		SELECT o.id::text, o.order_type, o.order_no, COALESCE(t.name,''),
		       ou.name, COALESCE(ou.address,''), COALESCE(ou.city,''), COALESCE(ou.phone,''),
		       COALESCE(ou.gstin,''), COALESCE(ou.fssai,''), COALESCE(ou.upi_id,'')
		FROM pos.bills b JOIN pos.orders o ON o.id=b.order_id JOIN core.outlets ou ON ou.id=b.outlet_id LEFT JOIN catalog.dining_tables t ON t.id=o.table_id
		WHERE b.id=$1::bigint AND b.outlet_id=$2::bigint`, billID, outletID).
		Scan(&bd.OrderID, &bd.OrderType, &no, &bd.TableName, &bd.Outlet.Name, &bd.Outlet.Address, &bd.Outlet.City,
			&bd.Outlet.Phone, &bd.Outlet.GSTIN, &bd.Outlet.FSSAI, &bd.Outlet.UPIID)
	if err != nil {
		return nil, err
	}
	bd.Label = label(bd.OrderType, bd.TableName, no)
	rows, err := d.Query(ctx, `
		SELECT id::text, kot_id::text, item_id::text, name, quantity, unit_price, COALESCE(note,''), status, '', outside_gst, weight_g, COALESCE(variant_name,''), modifiers
		FROM pos.order_items WHERE order_id=$1::bigint AND status='active' ORDER BY created_at, id`, bd.OrderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var it ItemView
		if err := rows.Scan(&it.ID, &it.KotID, &it.ItemID, &it.Name, &it.Qty, &it.UnitPrice, &it.Note, &it.Status, &it.VoidReason, &it.OutsideGST, &it.WeightG, &it.VariantName, &it.Modifiers); err != nil {
			return nil, err
		}
		bd.Lines = append(bd.Lines, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	var cu BillCustomer
	var cid *string
	err = d.QueryRow(ctx, `
		SELECT COALESCE(c.name, o.customer_name, ''), COALESCE(c.phone, o.customer_phone, ''), COALESCE(c.points,0), o.customer_id::text
		FROM pos.orders o LEFT JOIN loyalty.customers c ON c.id=o.customer_id WHERE o.id=$1::bigint`, bd.OrderID).Scan(&cu.Name, &cu.Phone, &cu.Points, &cid)
	if err != nil {
		return nil, err
	}
	if cu.Name != "" || cu.Phone != "" {
		cu.IsMember = cid != nil
		if cu.IsMember {
			_ = d.QueryRow(ctx, `SELECT COALESCE(sum(points),0) FROM loyalty.ledger WHERE bill_id=$1::bigint AND kind='earn'`, billID).Scan(&cu.PointsEarned)
		}
		bd.Customer = &cu
	}
	return bd, nil
}

type taxSettings struct {
	TaxMode, PriceMode string
	RateBP, ServiceBP  int
}

// calcOrder prices the active lines of an order with the given tax snapshot and discount.
func calcOrder(ctx context.Context, d dbq, orderID string, ts taxSettings, dtype string, dvalue, loyalty int64) (billing.Result, error) {
	rows, err := d.Query(ctx, `SELECT (unit_price + modifiers_total) * quantity, outside_gst FROM pos.order_items WHERE order_id=$1::bigint AND status='active'`, orderID)
	if err != nil {
		return billing.Result{}, err
	}
	defer rows.Close()
	var lines []billing.Line
	for rows.Next() {
		var l billing.Line
		if err := rows.Scan(&l.Amount, &l.OutsideGST); err != nil {
			return billing.Result{}, err
		}
		lines = append(lines, l)
	}
	if len(lines) == 0 {
		return billing.Result{}, userErr(409, "there are no items to bill")
	}
	res, err := billing.Calculate(billing.Input{
		Lines: lines, TaxMode: billing.TaxMode(ts.TaxMode), GSTRateBP: ts.RateBP, PriceMode: billing.PriceMode(ts.PriceMode),
		ServiceChargeBP: ts.ServiceBP, DiscountType: billing.DiscountType(dtype), DiscountValue: dvalue, LoyaltyDiscount: loyalty,
	})
	if err != nil {
		return res, userErr(400, "%s", err.Error())
	}
	return res, nil
}

// GenerateBill creates (or refreshes) the bill of an order. The invoice number is issued once and never reused.
func (h *Handler) GenerateBill(w http.ResponseWriter, r *http.Request) {
	oid, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		DiscountType  string `json:"discount_type"`
		DiscountValue int64  `json:"discount_value"`
		RedeemPoints  int64  `json:"redeem_points"` // loyalty points to use as discount (needs a customer on the order)
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	c := claims(r)
	outlet := outletOf(r)
	if in.DiscountType != "" && !c.Has("discount.apply") {
		httpx.Error(w, http.StatusForbidden, "you do not have permission to give discounts")
		return
	}

	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	tableID, status, err := lockOrder(r, tx, oid)
	if err != nil {
		h.fail(w, err)
		return
	}
	if status != "open" && status != "billed" {
		httpx.Error(w, http.StatusConflict, "this order is already closed")
		return
	}

	var code string
	var ts taxSettings
	if err := tx.QueryRow(r.Context(), `SELECT code, tax_mode, price_mode, gst_rate_bp, service_charge_bp FROM core.outlets WHERE id=$1::bigint`, outlet).
		Scan(&code, &ts.TaxMode, &ts.PriceMode, &ts.RateBP, &ts.ServiceBP); err != nil {
		httpx.Fail(w, err)
		return
	}
	res, err := calcOrder(r.Context(), tx, oid, ts, in.DiscountType, in.DiscountValue, 0)
	if err != nil {
		h.fail(w, err)
		return
	}
	limit, err := discountLimitBP(r.Context(), tx, outlet, c.Role)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if in.DiscountType != "" && res.Subtotal > 0 && res.DiscountAmount*10000 > int64(limit)*res.Subtotal {
		httpx.Error(w, http.StatusForbidden, fmt.Sprintf("you can give at most %s%% discount. Ask the manager or owner for more", pct(limit)))
		return
	}

	// loyalty points are an extra discount, checked against the programme rules (not against the role limit)
	var loyaltyAmt int64
	if in.RedeemPoints != 0 {
		if !c.Has("customer.manage") {
			httpx.Error(w, http.StatusForbidden, "you do not have permission to redeem points")
			return
		}
		var customerID string
		if err := tx.QueryRow(r.Context(), `SELECT COALESCE(customer_id::text,'') FROM pos.orders WHERE id=$1::bigint`, oid).Scan(&customerID); err != nil {
			httpx.Fail(w, err)
			return
		}
		loyaltyAmt, err = loyalty.Quote(r.Context(), tx, c.BrandID, customerID, in.RedeemPoints, res.Subtotal-res.DiscountAmount)
		if err != nil {
			if ue, ok := loyalty.AsUserError(err); ok {
				httpx.Error(w, ue.Status, ue.Msg)
			} else {
				httpx.Fail(w, err)
			}
			return
		}
		if res, err = calcOrder(r.Context(), tx, oid, ts, in.DiscountType, in.DiscountValue, loyaltyAmt); err != nil {
			h.fail(w, err)
			return
		}
	}

	var billID string
	err = tx.QueryRow(r.Context(), `SELECT id::text FROM pos.bills WHERE order_id=$1::bigint AND status='unpaid' AND deleted_at IS NULL FOR UPDATE`, oid).Scan(&billID)
	switch {
	case err == nil: // refresh the existing unpaid bill; same invoice number
		_, err = tx.Exec(r.Context(), `
			UPDATE pos.bills SET document_type=$2, tax_mode=$3, gst_rate_bp=$4, price_mode=$5, service_charge_bp=$6, subtotal=$7,
			       discount_type=NULLIF($8,''), discount_value=$9, discount_amount=$10, service_charge=$11, taxable_value=$12,
			       cgst=$13, sgst=$14, non_gst_amount=$15, round_off=$16, grand_total=$17, generated_by=$18::bigint,
			       discount_by=CASE WHEN $8 <> '' THEN $18::bigint END, loyalty_points=$19, loyalty_amount=$20
			WHERE id=$1::bigint`,
			billID, res.DocumentType, ts.TaxMode, ts.RateBP, ts.PriceMode, ts.ServiceBP, res.Subtotal, in.DiscountType, in.DiscountValue,
			res.DiscountAmount, res.ServiceCharge, res.TaxableValue, res.CGST, res.SGST, res.NonGSTAmount, res.RoundOff, res.GrandTotal, c.Subject,
			in.RedeemPoints, loyaltyAmt)
	case errors.Is(err, pgx.ErrNoRows):
		var n int
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO pos.invoice_counters (outlet_id, fin_year, last_number) VALUES ($1::bigint,$2,1)
			ON CONFLICT (outlet_id, fin_year) DO UPDATE SET last_number = invoice_counters.last_number + 1 RETURNING last_number`,
			outlet, finYear(time.Now())).Scan(&n); err != nil {
			httpx.Fail(w, err)
			return
		}
		invoice := fmt.Sprintf("%s/%s/%06d", code, finYear(time.Now()), n)
		// a SEPARATE, purely internal operational number (never the invoice number above), only when
		// this restaurant's CRM administrator has turned Bill Resequencing on; it can later be backfilled
		var seqNo *int
		if billResequencingOn(r.Context(), tx, c.BrandID) {
			var sn int
			if err := tx.QueryRow(r.Context(), `
				INSERT INTO pos.bill_seq_counters (outlet_id, last) VALUES ($1::bigint,1)
				ON CONFLICT (outlet_id) DO UPDATE SET last = bill_seq_counters.last + 1 RETURNING last`, outlet).Scan(&sn); err != nil {
				httpx.Fail(w, err)
				return
			}
			seqNo = &sn
		}
		err = tx.QueryRow(r.Context(), `
			INSERT INTO pos.bills (order_id, outlet_id, invoice_no, bill_seq_no, document_type, tax_mode, gst_rate_bp, price_mode, service_charge_bp,
			       subtotal, discount_type, discount_value, discount_amount, service_charge, taxable_value, cgst, sgst, non_gst_amount,
			       round_off, grand_total, generated_by, discount_by, loyalty_points, loyalty_amount)
			VALUES ($1::bigint,$2::bigint,$3,$4,$5,$6,$7,$8,$9,$10,NULLIF($11,''),$12,$13,$14,$15,$16,$17,$18,$19,$20,$21::bigint,
			       CASE WHEN $11 <> '' THEN $21::bigint END, $22, $23) RETURNING id::text`,
			oid, outlet, invoice, seqNo, res.DocumentType, ts.TaxMode, ts.RateBP, ts.PriceMode, ts.ServiceBP, res.Subtotal, in.DiscountType,
			in.DiscountValue, res.DiscountAmount, res.ServiceCharge, res.TaxableValue, res.CGST, res.SGST, res.NonGSTAmount,
			res.RoundOff, res.GrandTotal, c.Subject, in.RedeemPoints, loyaltyAmt).Scan(&billID)
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE pos.orders SET status='billed', bill_requested_at=COALESCE(bill_requested_at, now()) WHERE id=$1::bigint`, oid); err != nil {
		httpx.Fail(w, err)
		return
	}
	if tableID != nil {
		if _, err := tx.Exec(r.Context(), `UPDATE catalog.dining_tables SET status='bill_requested' WHERE id=$1::bigint`, *tableID); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	if in.DiscountType != "" {
		audit(r.Context(), tx, c.BrandID, outlet, c.Subject, "discount.apply", "bill", billID, map[string]any{"type": in.DiscountType, "value": in.DiscountValue, "amount": res.DiscountAmount})
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	h.N.Event(outlet, []string{"cashier", "waiter"}, "table.updated", map[string]any{"order_id": oid})
	bd, err := billDetail(r.Context(), h.DB, outlet, billID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	bd.DiscountLimitBP = &limit
	httpx.JSON(w, http.StatusOK, bd)
}

// GetBill returns a bill for printing. ?reprint=1 needs bill.reprint and leaves an audit trail.
func (h *Handler) GetBill(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	c := claims(r)
	if r.URL.Query().Get("reprint") == "1" {
		if !c.Has("bill.reprint") {
			httpx.Error(w, http.StatusForbidden, "you do not have permission to reprint bills")
			return
		}
		audit(r.Context(), h.DB, c.BrandID, outletOf(r), c.Subject, "bill.reprint", "bill", id, nil)
	}
	bd, err := billDetail(r.Context(), h.DB, outletOf(r), id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, bd)
}

// ======================= payment =======================

type payIn struct {
	Payments []struct {
		Method    string `json:"method"`
		Amount    int64  `json:"amount"`
		Reference string `json:"reference"`
	} `json:"payments"`
	ExpectedTotal int64 `json:"expected_total"` // what the cashier saw; refused if the order changed meanwhile
}

// Pay settles the bill (single or split payment) and frees the table.
func (h *Handler) Pay(w http.ResponseWriter, r *http.Request) {
	bid, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in payIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	c := claims(r)
	outlet := outletOf(r)
	if len(in.Payments) == 0 || len(in.Payments) > 6 {
		httpx.Error(w, http.StatusBadRequest, "add the payment (up to 6 parts)")
		return
	}
	var sum int64
	for _, p := range in.Payments {
		if p.Method != "cash" && p.Method != "upi" && p.Method != "card" && p.Method != "other" {
			httpx.Error(w, http.StatusBadRequest, "payment method must be cash, upi, card or other")
			return
		}
		if p.Amount <= 0 || len(p.Reference) > 60 {
			httpx.Error(w, http.StatusBadRequest, "each payment needs an amount above zero")
			return
		}
		sum += p.Amount
	}

	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())

	var oid, status, dtype, customerID string
	var dvalue, loyaltyPts, loyaltyAmt int64
	var ts taxSettings
	var deletedAt *time.Time
	err = tx.QueryRow(r.Context(), `
		SELECT b.order_id::text, b.status, COALESCE(b.discount_type,''), b.discount_value, b.loyalty_points, b.loyalty_amount,
		       COALESCE((SELECT o.customer_id::text FROM pos.orders o WHERE o.id=b.order_id),''),
		       b.tax_mode, b.price_mode, b.gst_rate_bp, b.service_charge_bp, b.deleted_at
		FROM pos.bills b WHERE b.id=$1::bigint AND b.outlet_id=$2::bigint FOR UPDATE`, bid, outlet).
		Scan(&oid, &status, &dtype, &dvalue, &loyaltyPts, &loyaltyAmt, &customerID, &ts.TaxMode, &ts.PriceMode, &ts.RateBP, &ts.ServiceBP, &deletedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, http.StatusNotFound, "bill not found")
		return
	} else if err != nil {
		httpx.Fail(w, err)
		return
	}
	if deletedAt != nil {
		httpx.Error(w, http.StatusConflict, "this bill has been deleted and can no longer be paid")
		return
	}
	if status != "unpaid" {
		httpx.Error(w, http.StatusConflict, "this bill is already "+status)
		return
	}
	tableID, ostatus, err := lockOrder(r, tx, oid)
	if err != nil {
		h.fail(w, err)
		return
	}
	if ostatus != "billed" && ostatus != "open" {
		httpx.Error(w, http.StatusConflict, "this order is closed")
		return
	}

	// money is only ever settled against the CURRENT order, with the bill's own tax snapshot
	res, err := calcOrder(r.Context(), tx, oid, ts, dtype, dvalue, loyaltyAmt)
	if err != nil {
		h.fail(w, err)
		return
	}
	if in.ExpectedTotal != 0 && in.ExpectedTotal != res.GrandTotal {
		httpx.Error(w, http.StatusConflict, "the order changed. Please open the bill again to see the new total")
		return
	}
	if sum != res.GrandTotal {
		httpx.Error(w, http.StatusBadRequest, fmt.Sprintf("payments add up to %.2f but the bill is %.2f", float64(sum)/100, float64(res.GrandTotal)/100))
		return
	}

	var shiftID string
	if err := tx.QueryRow(r.Context(), `SELECT id::text FROM pos.shifts WHERE outlet_id=$1::bigint AND opened_by::text=$2 AND closed_at IS NULL`, outlet, c.Subject).Scan(&shiftID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.Error(w, http.StatusConflict, "open your cash shift first")
			return
		}
		httpx.Fail(w, err)
		return
	}

	for _, p := range in.Payments {
		if _, err := tx.Exec(r.Context(), `INSERT INTO pos.payments (bill_id, outlet_id, method, amount, reference, received_by, shift_id)
			VALUES ($1::bigint,$2::bigint,$3,$4,NULLIF($5,''),$6::bigint,$7::bigint)`, bid, outlet, p.Method, p.Amount, strings.TrimSpace(p.Reference), c.Subject, shiftID); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	// redeemed points leave the customer account in the same transaction as the payment
	if loyaltyPts > 0 {
		if customerID == "" {
			httpx.Error(w, http.StatusConflict, "the customer was removed from this order. Open the bill again")
			return
		}
		if err := loyalty.Redeem(r.Context(), tx, bid, customerID, loyaltyPts, c.Subject); err != nil {
			if errors.Is(err, loyalty.ErrNotEnough) {
				httpx.Error(w, http.StatusConflict, err.Error()+". Open the bill again")
				return
			}
			httpx.Fail(w, err)
			return
		}
	}
	if _, err := tx.Exec(r.Context(), `
		UPDATE pos.bills SET status='paid', paid_at=now(), subtotal=$2, discount_amount=$3, service_charge=$4, taxable_value=$5,
		       cgst=$6, sgst=$7, non_gst_amount=$8, round_off=$9, grand_total=$10 WHERE id=$1::bigint`,
		bid, res.Subtotal, res.DiscountAmount, res.ServiceCharge, res.TaxableValue, res.CGST, res.SGST, res.NonGSTAmount, res.RoundOff, res.GrandTotal); err != nil {
		httpx.Fail(w, err)
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE pos.orders SET status='paid', closed_at=now() WHERE id=$1::bigint`, oid); err != nil {
		httpx.Fail(w, err)
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE pos.kots SET status='served', served_at=now() WHERE order_id=$1::bigint AND status IN ('new','preparing','ready')`, oid); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := freeTableIfIdle(r, tx, tableID); err != nil {
		httpx.Fail(w, err)
		return
	}
	// the QR session ends with the payment: an old QR photo becomes useless
	if tableID != nil {
		_, _ = tx.Exec(r.Context(), `UPDATE qr.device_sessions SET status='revoked' WHERE session_id IN (SELECT id FROM qr.table_sessions WHERE table_id=$1::bigint AND status IN ('pending','active'))`, *tableID)
		_, _ = tx.Exec(r.Context(), `UPDATE qr.table_sessions SET status='closed', closed_at=now() WHERE table_id=$1::bigint AND status IN ('pending','active')`, *tableID)
	}
	// other modules (stock deduction ...). A failing hook must never block taking money, so each one runs in a savepoint.
	for _, hook := range hooks.AfterPaid {
		sp, err := tx.Begin(r.Context())
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		if err := hook(r.Context(), sp, oid); err != nil {
			log.Printf("after-paid hook failed for order %s: %v", oid, err)
			_ = sp.Rollback(r.Context())
			continue
		}
		if err := sp.Commit(r.Context()); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	audit(r.Context(), tx, c.BrandID, outlet, c.Subject, "bill.paid", "bill", bid, map[string]any{"total": res.GrandTotal, "parts": len(in.Payments)})
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	h.N.Event(outlet, nil, "table.updated", map[string]any{"order_id": oid})
	h.N.Event(outlet, nil, "kot.updated", map[string]any{"order_id": oid})
	bd, err := billDetail(r.Context(), h.DB, outlet, bid)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, bd)
}

// ======================= cash shifts =======================

type shiftView struct {
	ID           string     `json:"id"`
	OpenedAt     time.Time  `json:"opened_at"`
	ClosedAt     *time.Time `json:"closed_at,omitempty"`
	OpeningCash  int64      `json:"opening_cash"`
	CashSales    int64      `json:"cash_sales"`
	UPISales     int64      `json:"upi_sales"`
	CardSales    int64      `json:"card_sales"`
	OtherSales   int64      `json:"other_sales"`
	Bills        int        `json:"bills"`
	ExpectedCash int64      `json:"expected_cash"`
	ClosingCash  *int64     `json:"closing_cash,omitempty"`
	Difference   *int64     `json:"difference,omitempty"`
}

func loadShift(ctx context.Context, d dbq, shiftID string) (*shiftView, error) {
	s := &shiftView{}
	err := d.QueryRow(ctx, `
		SELECT s.id::text, s.opened_at, s.closed_at, s.opening_cash, s.closing_cash,
		  COALESCE(sum(p.amount) FILTER (WHERE p.method='cash'),0), COALESCE(sum(p.amount) FILTER (WHERE p.method='upi'),0),
		  COALESCE(sum(p.amount) FILTER (WHERE p.method='card'),0), COALESCE(sum(p.amount) FILTER (WHERE p.method='other'),0),
		  count(DISTINCT p.bill_id)
		FROM pos.shifts s LEFT JOIN pos.payments p ON p.shift_id=s.id WHERE s.id=$1::bigint GROUP BY s.id`, shiftID).
		Scan(&s.ID, &s.OpenedAt, &s.ClosedAt, &s.OpeningCash, &s.ClosingCash, &s.CashSales, &s.UPISales, &s.CardSales, &s.OtherSales, &s.Bills)
	if err != nil {
		return nil, err
	}
	s.ExpectedCash = s.OpeningCash + s.CashSales
	if s.ClosingCash != nil {
		diff := *s.ClosingCash - s.ExpectedCash
		s.Difference = &diff
	}
	return s, nil
}

// CurrentShift returns my open shift (or {"shift": null}).
func (h *Handler) CurrentShift(w http.ResponseWriter, r *http.Request) {
	var id string
	err := h.DB.QueryRow(r.Context(), `SELECT id::text FROM pos.shifts WHERE outlet_id=$1::bigint AND opened_by::text=$2 AND closed_at IS NULL`,
		outletOf(r), claims(r).Subject).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.JSON(w, http.StatusOK, map[string]any{"shift": nil})
		return
	} else if err != nil {
		httpx.Fail(w, err)
		return
	}
	s, err := loadShift(r.Context(), h.DB, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"shift": s})
}

func (h *Handler) OpenShift(w http.ResponseWriter, r *http.Request) {
	var in struct {
		OpeningCash int64 `json:"opening_cash"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.OpeningCash < 0 || in.OpeningCash > 100_000_000 {
		httpx.Error(w, http.StatusBadRequest, "opening cash must be zero or more")
		return
	}
	var id string
	err := h.DB.QueryRow(r.Context(), `INSERT INTO pos.shifts (outlet_id, opened_by, opening_cash) VALUES ($1::bigint,$2::bigint,$3) RETURNING id::text`,
		outletOf(r), claims(r).Subject, in.OpeningCash).Scan(&id)
	if err != nil {
		var pe interface{ SQLState() string }
		if errors.As(err, &pe) && pe.SQLState() == "23505" {
			httpx.Error(w, http.StatusConflict, "you already have an open shift")
			return
		}
		httpx.Fail(w, err)
		return
	}
	s, err := loadShift(r.Context(), h.DB, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"shift": s})
}

func (h *Handler) CloseShift(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ClosingCash int64 `json:"closing_cash"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.ClosingCash < 0 || in.ClosingCash > 1_000_000_000 {
		httpx.Error(w, http.StatusBadRequest, "enter the counted cash")
		return
	}
	var id string
	err := h.DB.QueryRow(r.Context(), `SELECT id::text FROM pos.shifts WHERE outlet_id=$1::bigint AND opened_by::text=$2 AND closed_at IS NULL`,
		outletOf(r), claims(r).Subject).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, http.StatusConflict, "you have no open shift")
		return
	} else if err != nil {
		httpx.Fail(w, err)
		return
	}
	s, err := loadShift(r.Context(), h.DB, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if _, err := h.DB.Exec(r.Context(), `UPDATE pos.shifts SET closed_by=$2::bigint, closing_cash=$3, expected_cash=$4, closed_at=now() WHERE id=$1::bigint`,
		id, claims(r).Subject, in.ClosingCash, s.ExpectedCash); err != nil {
		httpx.Fail(w, err)
		return
	}
	s, err = loadShift(r.Context(), h.DB, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	c := claims(r)
	audit(r.Context(), h.DB, c.BrandID, outletOf(r), c.Subject, "shift.close", "shift", id, map[string]any{"expected": s.ExpectedCash, "counted": in.ClosingCash})
	httpx.JSON(w, http.StatusOK, map[string]any{"shift": s})
}

type billFound struct {
	ID        string    `json:"id"`
	InvoiceNo string    `json:"invoice_no"`
	Label     string    `json:"label"`
	Status    string    `json:"status"` // unpaid | paid
	Total     int64     `json:"total"`
	At        time.Time `json:"at"`
}

// FindBills looks a bill up by (part of) its invoice number, the order number or the table name.
// Used by the cashier's "Bill No" search; only the last 30 days, newest first, at most 20.
func (h *Handler) FindBills(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" || len(q) > 40 {
		httpx.JSON(w, http.StatusOK, []billFound{})
		return
	}
	rows, err := h.DB.Query(r.Context(), `
		SELECT b.id::text, b.invoice_no, o.order_type, o.order_no, COALESCE(t.name,''), b.status, b.grand_total, COALESCE(b.paid_at, b.created_at)
		FROM pos.bills b JOIN pos.orders o ON o.id=b.order_id LEFT JOIN catalog.dining_tables t ON t.id=o.table_id
		WHERE b.outlet_id=$1::bigint AND b.status <> 'void' AND b.deleted_at IS NULL AND b.created_at > now() - interval '30 days'
		  AND (b.invoice_no ILIKE '%'||$2||'%' OR o.order_no::text = $2 OR t.name ILIKE $2)
		ORDER BY b.created_at DESC LIMIT 20`, outletOf(r), q)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []billFound{}
	for rows.Next() {
		var b billFound
		var otype, tname string
		var no int
		if err := rows.Scan(&b.ID, &b.InvoiceNo, &otype, &no, &tname, &b.Status, &b.Total, &b.At); err != nil {
			httpx.Fail(w, err)
			return
		}
		b.Label = label(otype, tname, no)
		out = append(out, b)
	}
	httpx.JSON(w, http.StatusOK, out)
}

// discountLimitBP is the most discount (basis points of the bill) this role may give at this outlet.
// The owner is never limited; the cashier and manager limits are set by the owner in Outlet settings.
func discountLimitBP(ctx context.Context, d dbq, outletID, role string) (int, error) {
	if role == "owner" {
		return 10000, nil
	}
	col := "cashier_max_discount_bp"
	if role == "manager" {
		col = "manager_max_discount_bp"
	}
	var limit int
	err := d.QueryRow(ctx, `SELECT `+col+` FROM core.outlets WHERE id=$1::bigint`, outletID).Scan(&limit)
	return limit, err
}

// pct shows basis points as a percentage without trailing zeros (1050 -> "10.5", 1000 -> "10").
func pct(bp int) string {
	if bp%100 == 0 {
		return fmt.Sprintf("%d", bp/100)
	}
	return fmt.Sprintf("%.2f", float64(bp)/100)
}
