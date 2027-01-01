package orders

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/crew/online-pos/backend/internal/billing"
	"github.com/crew/online-pos/backend/internal/hooks"
	"github.com/jackc/pgx/v5"
)

// Pay-first orders (QR): the cart is priced once (Quote) and saved. Only after the money is confirmed does
// PlacePaid create the order, the KOT, the paid bill and the payment, all in one transaction and at the QUOTED
// prices, so a price change or a sold-out dish in between can never break an order that is already paid.

type QuoteLine struct {
	ItemID     string    `json:"item_id"`
	Name       string    `json:"name"`
	Qty        int       `json:"qty"`
	UnitPrice  int64     `json:"unit_price"` // one piece, size and add-ons included
	OutsideGST bool      `json:"outside_gst"`
	Note       string    `json:"note,omitempty"`
	Variant    string    `json:"variant_name,omitempty"`
	Mods       []ModView `json:"modifiers,omitempty"`
}

type Quote struct {
	Lines     []QuoteLine `json:"lines"`
	TaxMode   string      `json:"tax_mode"`
	PriceMode string      `json:"price_mode"`
	RateBP    int         `json:"gst_rate_bp"`
	ServiceBP int         `json:"service_charge_bp"`
}

// Total runs the normal bill calculation on the quoted lines.
func (q *Quote) Total() (billing.Result, error) {
	lines := make([]billing.Line, 0, len(q.Lines))
	for _, l := range q.Lines {
		lines = append(lines, billing.Line{Amount: l.UnitPrice * int64(l.Qty), OutsideGST: l.OutsideGST})
	}
	return billing.Calculate(billing.Input{
		Lines: lines, TaxMode: billing.TaxMode(q.TaxMode), GSTRateBP: q.RateBP, PriceMode: billing.PriceMode(q.PriceMode), ServiceChargeBP: q.ServiceBP,
	})
}

// QuoteItems prices a guest's cart from the database (never from the browser).
func QuoteItems(ctx context.Context, d dbq, brandID, outletID string, items []ItemReq) (*Quote, error) {
	prices, err := PriceItems(ctx, d, brandID, outletID, items)
	if err != nil {
		return nil, err
	}
	opts, err := resolveOptions(ctx, d, brandID, items, prices)
	if err != nil {
		return nil, err
	}
	q := &Quote{}
	if err := d.QueryRow(ctx, `SELECT tax_mode, price_mode, gst_rate_bp, service_charge_bp FROM core.outlets WHERE id=$1::bigint`, outletID).
		Scan(&q.TaxMode, &q.PriceMode, &q.RateBP, &q.ServiceBP); err != nil {
		return nil, err
	}
	for i, it := range items {
		p := prices[it.ItemID]
		if p.SoldBy == "weight" {
			return nil, userErr(400, "%s is sold by weight. Please ask the staff", p.Name)
		}
		if it.WeightG > 0 || it.Amount > 0 {
			return nil, userErr(400, "%s is not sold by weight", p.Name)
		}
		q.Lines = append(q.Lines, QuoteLine{ItemID: it.ItemID, Name: p.Name, Qty: it.Qty, UnitPrice: opts[i].Price,
			OutsideGST: p.OutsideGST, Note: it.Note, Variant: opts[i].Variant, Mods: opts[i].Mods})
	}
	return q, nil
}

type PaidParams struct {
	OutletID, BrandID, TableID, DeviceSessionID string
	CustomerName                                string
	Quote                                       *Quote
	Amount                                      int64  // what was paid; must equal the quoted total
	Method                                      string // cash | upi | card | other
	Reference                                   string
	UserID, ShiftID                             *string // the cashier who confirmed; nil for an online payment
}

// PlacePaid turns a paid cart into a kitchen ticket. The order is closed ("paid") from the start, the KOT is "new".
func PlacePaid(ctx context.Context, tx pgx.Tx, p PaidParams) (*KOTResult, error) {
	total, err := p.Quote.Total()
	if err != nil {
		return nil, err
	}
	if total.GrandTotal != p.Amount {
		return nil, fmt.Errorf("paid %d but the quote is %d", p.Amount, total.GrandTotal)
	}
	res := &KOTResult{}
	var code string
	if err := tx.QueryRow(ctx, `SELECT t.name, o.code FROM catalog.dining_tables t JOIN core.outlets o ON o.id=t.outlet_id WHERE t.id=$1::bigint AND t.outlet_id=$2::bigint`,
		p.TableID, p.OutletID).Scan(&res.TableName, &code); err != nil {
		return nil, err
	}
	orderNo, err := nextCounter(ctx, tx, "order_counters", p.OutletID)
	if err != nil {
		return nil, err
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO pos.orders (outlet_id, order_no, order_date, order_type, source, table_id, customer_name, status, closed_at, created_by)
		VALUES ($1::bigint,$2,$3::date,'dine_in','qr',$4::bigint,NULLIF($5,''),'paid',now(),$6::bigint) RETURNING id::text`,
		p.OutletID, orderNo, today(), p.TableID, p.CustomerName, p.UserID).Scan(&res.OrderID); err != nil {
		return nil, err
	}
	res.Label = label("dine_in", res.TableName, orderNo)
	if res.KotNo, err = nextCounter(ctx, tx, "kot_counters", p.OutletID); err != nil {
		return nil, err
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO pos.kots (order_id, outlet_id, kot_no, kot_date, status, source, device_session_id, created_by)
		VALUES ($1::bigint,$2::bigint,$3,$4::date,'new','qr',$5::bigint,$6::bigint) RETURNING id::text`,
		res.OrderID, p.OutletID, res.KotNo, today(), p.DeviceSessionID, p.UserID).Scan(&res.KotID); err != nil {
		return nil, err
	}
	for _, l := range p.Quote.Lines {
		mods := l.Mods
		if mods == nil {
			mods = []ModView{}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO pos.order_items (order_id, kot_id, item_id, name, unit_price, quantity, outside_gst, note, added_by, created_at, variant_name, modifiers)
			VALUES ($1::bigint,$2::bigint,$3::bigint,$4,$5,$6,$7,NULLIF($8,''),$9::bigint,clock_timestamp(),NULLIF($10,''),$11)`,
			res.OrderID, res.KotID, l.ItemID, l.Name, l.UnitPrice, l.Qty, l.OutsideGST, l.Note, p.UserID, l.Variant, mods); err != nil {
			return nil, err
		}
		res.ItemCount += l.Qty
	}

	var n int
	fy := finYear(time.Now())
	if err := tx.QueryRow(ctx, `
		INSERT INTO pos.invoice_counters (outlet_id, fin_year, last_number) VALUES ($1::bigint,$2,1)
		ON CONFLICT (outlet_id, fin_year) DO UPDATE SET last_number = invoice_counters.last_number + 1 RETURNING last_number`, p.OutletID, fy).Scan(&n); err != nil {
		return nil, err
	}
	var billID string
	if err := tx.QueryRow(ctx, `
		INSERT INTO pos.bills (order_id, outlet_id, invoice_no, document_type, tax_mode, gst_rate_bp, price_mode, service_charge_bp, subtotal,
		       service_charge, taxable_value, cgst, sgst, non_gst_amount, round_off, grand_total, generated_by, status, paid_at)
		VALUES ($1::bigint,$2::bigint,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17::bigint,'paid',now()) RETURNING id::text`,
		res.OrderID, p.OutletID, fmt.Sprintf("%s/%s/%06d", code, fy, n), total.DocumentType, p.Quote.TaxMode, p.Quote.RateBP, p.Quote.PriceMode, p.Quote.ServiceBP,
		total.Subtotal, total.ServiceCharge, total.TaxableValue, total.CGST, total.SGST, total.NonGSTAmount, total.RoundOff, total.GrandTotal, p.UserID).Scan(&billID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO pos.payments (bill_id, outlet_id, method, amount, reference, received_by, shift_id)
		VALUES ($1::bigint,$2::bigint,$3,$4,NULLIF($5,''),$6::bigint,$7::bigint)`, billID, p.OutletID, p.Method, p.Amount, p.Reference, p.UserID, p.ShiftID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE catalog.dining_tables SET status='occupied' WHERE id=$1::bigint AND status='free'`, p.TableID); err != nil {
		return nil, err
	}
	if err := runAfterPaid(ctx, tx, res.OrderID); err != nil {
		return nil, err
	}
	user := ""
	if p.UserID != nil {
		user = *p.UserID
	}
	audit(ctx, tx, p.BrandID, p.OutletID, user, "bill.paid", "bill", billID, map[string]any{"total": p.Amount, "parts": 1, "qr_prepaid": true})
	return res, nil
}

// runAfterPaid lets other modules react (stock deduction ...). A failing hook must never block taking money, so
// each one runs in a savepoint.
func runAfterPaid(ctx context.Context, tx pgx.Tx, orderID string) error {
	for _, hook := range hooks.AfterPaid {
		sp, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		if err := hook(ctx, sp, orderID); err != nil {
			log.Printf("after-paid hook failed for order %s: %v", orderID, err)
			_ = sp.Rollback(ctx)
			continue
		}
		if err := sp.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

// OpenShift returns the cashier's open shift; taking money needs one.
func OpenShift(ctx context.Context, d dbq, outletID, userID string) (string, error) {
	var id string
	err := d.QueryRow(ctx, `SELECT id::text FROM pos.shifts WHERE outlet_id=$1::bigint AND opened_by::text=$2 AND closed_at IS NULL`, outletID, userID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", userErr(409, "open your cash shift first")
	}
	return id, err
}
