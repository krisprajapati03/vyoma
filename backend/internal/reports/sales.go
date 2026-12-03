package reports

import (
	"context"
	"net/http"
	"sort"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
)

// ======================= sales summary =======================

type dayRow struct {
	Date          string `json:"date"`
	Bills         int64  `json:"bills"`
	Subtotal      int64  `json:"subtotal"`
	Discount      int64  `json:"discount"`
	ServiceCharge int64  `json:"service_charge"`
	Taxable       int64  `json:"taxable"`
	CGST          int64  `json:"cgst"`
	SGST          int64  `json:"sgst"`
	NonGST        int64  `json:"non_gst"`
	RoundOff      int64  `json:"round_off"`
	Total         int64  `json:"total"`
}

func (a *dayRow) add(b dayRow) {
	a.Bills += b.Bills
	a.Subtotal += b.Subtotal
	a.Discount += b.Discount
	a.ServiceCharge += b.ServiceCharge
	a.Taxable += b.Taxable
	a.CGST += b.CGST
	a.SGST += b.SGST
	a.NonGST += b.NonGST
	a.RoundOff += b.RoundOff
	a.Total += b.Total
}

func (h *Handler) dayRows(ctx context.Context, outlet string, d dateRange) ([]dayRow, error) {
	rows, err := h.DB.Query(ctx, `
		SELECT (b.paid_at AT TIME ZONE 'Asia/Kolkata')::date::text, count(*), sum(b.subtotal), sum(b.discount_amount),
		       sum(b.service_charge), sum(b.taxable_value), sum(b.cgst), sum(b.sgst), sum(b.non_gst_amount),
		       sum(b.round_off), sum(b.grand_total)
		FROM pos.bills b WHERE`+billWhere+`GROUP BY 1 ORDER BY 1`, outlet, d.FromS(), d.ToS())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	have := map[string]dayRow{}
	for rows.Next() {
		var x dayRow
		if err := rows.Scan(&x.Date, &x.Bills, &x.Subtotal, &x.Discount, &x.ServiceCharge, &x.Taxable, &x.CGST, &x.SGST, &x.NonGST, &x.RoundOff, &x.Total); err != nil {
			return nil, err
		}
		have[x.Date] = x
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]dayRow, 0, d.Days())
	for t := d.From; !t.After(d.To); t = t.AddDate(0, 0, 1) { // every day, zero when quiet (good for charts)
		s := t.Format(dateLayout)
		x, ok := have[s]
		if !ok {
			x = dayRow{Date: s}
		}
		out = append(out, x)
	}
	return out, nil
}

func (h *Handler) Summary(w http.ResponseWriter, r *http.Request) {
	d, ok := parseRange(w, r)
	if !ok {
		return
	}
	outlet := auth.OutletID(r.Context())
	days, err := h.dayRows(r.Context(), outlet, d)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	prevDays, err := h.dayRows(r.Context(), outlet, d.previous())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	var tot, prev dayRow
	for _, x := range days {
		tot.add(x)
	}
	for _, x := range prevDays {
		prev.add(x)
	}
	tot.Date, prev.Date = "Total", "Previous period"
	body := map[string]any{
		"from": d.FromS(), "to": d.ToS(), "days": days, "totals": tot, "average_bill": avg(tot.Total, tot.Bills),
		"previous": map[string]any{
			"from": d.previous().FromS(), "to": d.previous().ToS(), "bills": prev.Bills, "total": prev.Total,
			"total_change_pct": pctChange(tot.Total, prev.Total), "bills_change_pct": pctChange(tot.Bills, prev.Bills),
		},
	}
	reply(w, r, "sales-summary", d, body, func() csvTable {
		t := csvTable{Header: []string{"Date", "Bills", "Subtotal", "Discount", "Service charge", "Taxable value", "CGST", "SGST", "Non-GST amount", "Round-off", "Total"}}
		for _, x := range append(days, tot) {
			t.Rows = append(t.Rows, []string{x.Date, itoa(x.Bills), rs(x.Subtotal), rs(x.Discount), rs(x.ServiceCharge), rs(x.Taxable), rs(x.CGST), rs(x.SGST), rs(x.NonGST), rs(x.RoundOff), rs(x.Total)})
		}
		return t
	})
}

// ======================= item-wise sales =======================

type itemRow struct {
	ItemID     string  `json:"item_id"`
	Item       string  `json:"item"`
	Category   string  `json:"category"`
	SoldBy     string  `json:"sold_by"`  // unit | weight
	Qty        int64   `json:"qty"`      // pieces (items sold by unit)
	WeightG    int64   `json:"weight_g"` // grams (items sold by weight)
	Bills      int64   `json:"bills"`    // in how many bills it was sold
	Amount     int64   `json:"amount"`
	SharePct   float64 `json:"share_pct"`
	VoidQty    int64   `json:"void_qty"`
	VoidAmount int64   `json:"void_amount"`
}

type categoryRow struct {
	Category   string  `json:"category"`
	Qty        int64   `json:"qty"`
	WeightG    int64   `json:"weight_g"`
	Amount     int64   `json:"amount"`
	SharePct   float64 `json:"share_pct"`
	VoidQty    int64   `json:"void_qty"`
	VoidAmount int64   `json:"void_amount"`
}

// itemRows: lines of paid bills. Amount is the line value (price + modifiers) x qty before bill discount and tax.
// Voided lines (order_items.status = 'void') are never part of qty/amount, they are reported in void_*.
func (h *Handler) itemRows(ctx context.Context, outlet string, d dateRange) ([]itemRow, error) {
	// Items sold by weight report GRAMS. A line sold before the item became "by weight" (one whole unit = 1 Kg) counts as 1000 g.
	rows, err := h.DB.Query(ctx, `
		SELECT oi.item_id::text, i.name, COALESCE(c.name, 'Uncategorised'), i.sold_by,
		       COALESCE(sum(oi.quantity) FILTER (WHERE oi.status = 'active'), 0),
		       COALESCE(sum(CASE WHEN i.sold_by = 'weight' THEN COALESCE(oi.weight_g, oi.quantity * 1000) ELSE 0 END) FILTER (WHERE oi.status = 'active'), 0),
		       count(DISTINCT oi.order_id) FILTER (WHERE oi.status = 'active'),
		       COALESCE(sum((oi.unit_price + oi.modifiers_total) * oi.quantity) FILTER (WHERE oi.status = 'active'), 0),
		       COALESCE(sum(oi.quantity) FILTER (WHERE oi.status = 'void'), 0),
		       COALESCE(sum((oi.unit_price + oi.modifiers_total) * oi.quantity) FILTER (WHERE oi.status = 'void'), 0)
		FROM pos.bills b
		JOIN pos.order_items oi ON oi.order_id = b.order_id
		JOIN catalog.items i ON i.id = oi.item_id
		LEFT JOIN catalog.categories c ON c.id = i.category_id
		WHERE`+billWhere+`GROUP BY oi.item_id, i.name, c.name, i.sold_by
		ORDER BY 8 DESC, 3, i.name`, outlet, d.FromS(), d.ToS())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []itemRow{}
	var total int64
	for rows.Next() {
		var x itemRow
		if err := rows.Scan(&x.ItemID, &x.Item, &x.Category, &x.SoldBy, &x.Qty, &x.WeightG, &x.Bills, &x.Amount, &x.VoidQty, &x.VoidAmount); err != nil {
			return nil, err
		}
		total += x.Amount
		out = append(out, x)
	}
	for i := range out {
		out[i].SharePct = share(out[i].Amount, total)
	}
	return out, rows.Err()
}

func (h *Handler) Items(w http.ResponseWriter, r *http.Request) {
	d, ok := parseRange(w, r)
	if !ok {
		return
	}
	items, err := h.itemRows(r.Context(), auth.OutletID(r.Context()), d)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	cats := map[string]*categoryRow{}
	var total, totalQty, totalWeight, voidQty, voidAmt int64
	for _, x := range items {
		c := cats[x.Category]
		if c == nil {
			c = &categoryRow{Category: x.Category}
			cats[x.Category] = c
		}
		if x.SoldBy == "weight" {
			c.WeightG += x.WeightG
			totalWeight += x.WeightG
		} else {
			c.Qty += x.Qty
			totalQty += x.Qty
		}
		c.Amount += x.Amount
		c.VoidQty += x.VoidQty
		c.VoidAmount += x.VoidAmount
		total += x.Amount
		voidQty += x.VoidQty
		voidAmt += x.VoidAmount
	}
	catList := make([]categoryRow, 0, len(cats))
	for _, c := range cats {
		c.SharePct = share(c.Amount, total)
		catList = append(catList, *c)
	}
	sort.Slice(catList, func(i, j int) bool {
		if catList[i].Amount != catList[j].Amount {
			return catList[i].Amount > catList[j].Amount
		}
		return catList[i].Category < catList[j].Category
	})
	body := map[string]any{
		"from": d.FromS(), "to": d.ToS(), "items": items, "categories": catList,
		"totals": map[string]int64{"qty": totalQty, "weight_g": totalWeight, "amount": total, "void_qty": voidQty, "void_amount": voidAmt},
	}
	reply(w, r, "item-sales", d, body, func() csvTable {
		t := csvTable{Header: []string{"Item", "Category", "Sold by", "Qty (pieces)", "Weight (kg)", "Bills", "Amount", "Share %", "Voided qty", "Voided amount"}}
		for _, x := range items {
			pieces, kg, by := itoa(x.Qty), "", "Per piece"
			if x.SoldBy == "weight" {
				pieces, kg, by = "", kgText(x.WeightG), "By weight"
			}
			t.Rows = append(t.Rows, []string{txt(x.Item), txt(x.Category), by, pieces, kg, itoa(x.Bills), rs(x.Amount), ftoa(x.SharePct), itoa(x.VoidQty), rs(x.VoidAmount)})
		}
		t.Rows = append(t.Rows, []string{"Total", "", "", itoa(totalQty), kgText(totalWeight), "", rs(total), "", itoa(voidQty), rs(voidAmt)})
		return t
	})
}

// ======================= payment modes =======================

type payRow struct {
	Method   string  `json:"method"`
	Count    int64   `json:"count"`
	Bills    int64   `json:"bills"`
	Amount   int64   `json:"amount"`
	SharePct float64 `json:"share_pct"`
}

func (h *Handler) payRows(ctx context.Context, outlet string, d dateRange) ([]payRow, int64, error) {
	rows, err := h.DB.Query(ctx, `
		SELECT p.method, count(*), count(DISTINCT p.bill_id), sum(p.amount)
		FROM pos.bills b JOIN pos.payments p ON p.bill_id = b.id
		WHERE`+billWhere+`GROUP BY p.method`, outlet, d.FromS(), d.ToS())
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	have := map[string]payRow{}
	var total int64
	for rows.Next() {
		var x payRow
		if err := rows.Scan(&x.Method, &x.Count, &x.Bills, &x.Amount); err != nil {
			return nil, 0, err
		}
		total += x.Amount
		have[x.Method] = x
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	out := []payRow{}
	for _, m := range []string{"cash", "upi", "card", "other"} {
		x := have[m]
		x.Method = m
		x.SharePct = share(x.Amount, total)
		out = append(out, x)
	}
	return out, total, nil
}

func (h *Handler) Payments(w http.ResponseWriter, r *http.Request) {
	d, ok := parseRange(w, r)
	if !ok {
		return
	}
	outlet := auth.OutletID(r.Context())
	modes, total, err := h.payRows(r.Context(), outlet, d)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	// split payments: paid bills that used more than one payment line
	var paid, split int64
	err = h.DB.QueryRow(r.Context(), `
		SELECT count(*), count(*) FILTER (WHERE n > 1) FROM (
			SELECT b.id, count(p.id) n FROM pos.bills b LEFT JOIN pos.payments p ON p.bill_id = b.id
			WHERE`+billWhere+`GROUP BY b.id) x`, outlet, d.FromS(), d.ToS()).Scan(&paid, &split)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	body := map[string]any{"from": d.FromS(), "to": d.ToS(), "modes": modes, "total": total, "bills": paid, "split_bills": split}
	reply(w, r, "payment-modes", d, body, func() csvTable {
		t := csvTable{Header: []string{"Mode", "Payments", "Bills", "Amount", "Share %"}}
		var c int64
		for _, x := range modes {
			c += x.Count
			t.Rows = append(t.Rows, []string{x.Method, itoa(x.Count), itoa(x.Bills), rs(x.Amount), ftoa(x.SharePct)})
		}
		t.Rows = append(t.Rows, []string{"Total", itoa(c), itoa(paid), rs(total), ""})
		t.Rows = append(t.Rows, []string{"Bills paid with split payment", "", itoa(split), "", ""})
		return t
	})
}

// ======================= GST =======================

type gstRate struct {
	RateBP   int   `json:"rate_bp"`
	Bills    int64 `json:"bills"`
	Taxable  int64 `json:"taxable"`
	CGST     int64 `json:"cgst"`
	SGST     int64 `json:"sgst"`
	TotalTax int64 `json:"total_tax"`
}

type nonTaxLine struct {
	Label  string `json:"label"`
	Bills  int64  `json:"bills"`
	Amount int64  `json:"amount"`
}

type invoiceRow struct {
	InvoiceNo string `json:"invoice_no"`
	Date      string `json:"date"`
	DocType   string `json:"document_type"`
	RateBP    int    `json:"gst_rate_bp"`
	Taxable   int64  `json:"taxable"`
	CGST      int64  `json:"cgst"`
	SGST      int64  `json:"sgst"`
	NonGST    int64  `json:"non_gst"`
	RoundOff  int64  `json:"round_off"`
	Total     int64  `json:"total"`
}

func (h *Handler) GST(w http.ResponseWriter, r *http.Request) {
	d, ok := parseRange(w, r)
	if !ok {
		return
	}
	outlet, ctx := auth.OutletID(r.Context()), r.Context()
	rows, err := h.DB.Query(ctx, `
		SELECT b.gst_rate_bp, count(*), sum(b.taxable_value), sum(b.cgst), sum(b.sgst)
		FROM pos.bills b WHERE`+billWhere+`AND b.document_type = 'tax_invoice' GROUP BY 1 ORDER BY 1`, outlet, d.FromS(), d.ToS())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	rates := []gstRate{}
	var tot gstRate
	for rows.Next() {
		var x gstRate
		if err := rows.Scan(&x.RateBP, &x.Bills, &x.Taxable, &x.CGST, &x.SGST); err != nil {
			rows.Close()
			httpx.Fail(w, err)
			return
		}
		x.TotalTax = x.CGST + x.SGST
		tot.Bills += x.Bills
		tot.Taxable += x.Taxable
		tot.CGST += x.CGST
		tot.SGST += x.SGST
		tot.TotalTax += x.TotalTax
		rates = append(rates, x)
	}
	rows.Close()

	var bos, nong nonTaxLine
	bos.Label, nong.Label = "Bill of supply / composition (no GST charged)", "Non-GST items (outside GST, e.g. alcohol)"
	err = h.DB.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE b.document_type = 'bill_of_supply'),
		       COALESCE(sum(b.taxable_value) FILTER (WHERE b.document_type = 'bill_of_supply'), 0),
		       count(*) FILTER (WHERE b.non_gst_amount > 0), COALESCE(sum(b.non_gst_amount), 0)
		FROM pos.bills b WHERE`+billWhere, outlet, d.FromS(), d.ToS()).Scan(&bos.Bills, &bos.Amount, &nong.Bills, &nong.Amount)
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	reg, err := h.DB.Query(ctx, `
		SELECT b.invoice_no, (b.paid_at AT TIME ZONE 'Asia/Kolkata')::date::text, b.document_type, b.gst_rate_bp,
		       b.taxable_value, b.cgst, b.sgst, b.non_gst_amount, b.round_off, b.grand_total
		FROM pos.bills b WHERE`+billWhere+`ORDER BY b.paid_at, b.invoice_no`, outlet, d.FromS(), d.ToS())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer reg.Close()
	invoices := []invoiceRow{}
	for reg.Next() {
		var x invoiceRow
		if err := reg.Scan(&x.InvoiceNo, &x.Date, &x.DocType, &x.RateBP, &x.Taxable, &x.CGST, &x.SGST, &x.NonGST, &x.RoundOff, &x.Total); err != nil {
			httpx.Fail(w, err)
			return
		}
		invoices = append(invoices, x)
	}
	if err := reg.Err(); err != nil {
		httpx.Fail(w, err)
		return
	}
	body := map[string]any{"from": d.FromS(), "to": d.ToS(), "rates": rates, "totals": tot,
		"bill_of_supply": bos, "non_gst": nong, "invoices": invoices}

	reply(w, r, "gst-register", d, body, func() csvTable {
		t := csvTable{Header: []string{"Invoice no", "Date", "Document type", "GST rate %", "Taxable value", "CGST", "SGST", "Non-GST amount", "Round-off", "Invoice total"}}
		for _, x := range invoices {
			t.Rows = append(t.Rows, []string{txt(x.InvoiceNo), x.Date, x.DocType, ftoa(float64(x.RateBP) / 100), rs(x.Taxable), rs(x.CGST), rs(x.SGST), rs(x.NonGST), rs(x.RoundOff), rs(x.Total)})
		}
		return t
	})
}

// ======================= hourly + weekday =======================

type hourRow struct {
	Hour  int   `json:"hour"`
	Bills int64 `json:"bills"`
	Sales int64 `json:"sales"`
}

type weekdayRow struct {
	Weekday   int    `json:"weekday"` // 0 = Sunday
	Name      string `json:"name"`
	Days      int64  `json:"days"`
	Bills     int64  `json:"bills"`
	Sales     int64  `json:"sales"`
	AvgPerDay int64  `json:"avg_per_day"`
}

var weekdayNames = []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}

func (h *Handler) Hourly(w http.ResponseWriter, r *http.Request) {
	d, ok := parseRange(w, r)
	if !ok {
		return
	}
	outlet, ctx := auth.OutletID(r.Context()), r.Context()
	hours := make([]hourRow, 24)
	for i := range hours {
		hours[i].Hour = i
	}
	rows, err := h.DB.Query(ctx, `
		SELECT extract(hour FROM b.paid_at AT TIME ZONE 'Asia/Kolkata')::int, count(*), sum(b.grand_total)
		FROM pos.bills b WHERE`+billWhere+`GROUP BY 1`, outlet, d.FromS(), d.ToS())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	for rows.Next() {
		var hr hourRow
		if err := rows.Scan(&hr.Hour, &hr.Bills, &hr.Sales); err != nil {
			rows.Close()
			httpx.Fail(w, err)
			return
		}
		hours[hr.Hour] = hr
	}
	rows.Close()
	wd := make([]weekdayRow, 7)
	for i := range wd {
		wd[i].Weekday, wd[i].Name = i, weekdayNames[i]
	}
	// days = how many of that weekday fall in the range (quiet days pull the average down)
	for t := d.From; !t.After(d.To); t = t.AddDate(0, 0, 1) {
		wd[int(t.Weekday())].Days++
	}
	rows2, err := h.DB.Query(ctx, `
		SELECT extract(dow FROM b.paid_at AT TIME ZONE 'Asia/Kolkata')::int, count(*), sum(b.grand_total)
		FROM pos.bills b WHERE`+billWhere+`GROUP BY 1`, outlet, d.FromS(), d.ToS())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	for rows2.Next() {
		var n int
		var bills, sales int64
		if err := rows2.Scan(&n, &bills, &sales); err != nil {
			rows2.Close()
			httpx.Fail(w, err)
			return
		}
		wd[n].Bills, wd[n].Sales = bills, sales
	}
	rows2.Close()
	for i := range wd {
		wd[i].AvgPerDay = avg(wd[i].Sales, wd[i].Days)
	}
	peak, best := -1, int64(0)
	for _, x := range hours {
		if x.Sales > best {
			best, peak = x.Sales, x.Hour
		}
	}
	var peakHour any
	if peak >= 0 {
		peakHour = peak
	}
	body := map[string]any{"from": d.FromS(), "to": d.ToS(), "hours": hours, "weekdays": wd, "peak_hour": peakHour}
	reply(w, r, "hourly-sales", d, body, func() csvTable {
		t := csvTable{Header: []string{"Section", "Label", "Bills", "Sales", "Average per day"}}
		for _, x := range hours {
			t.Rows = append(t.Rows, []string{"Hour (IST)", hourLabel(x.Hour), itoa(x.Bills), rs(x.Sales), ""})
		}
		for _, x := range wd {
			t.Rows = append(t.Rows, []string{"Weekday", x.Name, itoa(x.Bills), rs(x.Sales), rs(x.AvgPerDay)})
		}
		return t
	})
}

// ======================= today (dashboard widget) =======================

func (h *Handler) Today(w http.ResponseWriter, r *http.Request) {
	outlet, ctx := auth.OutletID(r.Context()), r.Context()
	d := dateRange{From: todayIST(), To: todayIST()}
	var bills, sales int64
	if err := h.DB.QueryRow(ctx, `SELECT count(*), COALESCE(sum(b.grand_total), 0) FROM pos.bills b WHERE`+billWhere,
		outlet, d.FromS(), d.ToS()).Scan(&bills, &sales); err != nil {
		httpx.Fail(w, err)
		return
	}
	items, err := h.itemRows(ctx, outlet, d)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Qty > items[j].Qty })
	if len(items) > 5 {
		items = items[:5]
	}
	pays, _, err := h.payRows(ctx, outlet, d)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	var open int64
	if err := h.DB.QueryRow(ctx, `SELECT count(*) FROM pos.orders WHERE outlet_id = $1::bigint AND status IN ('open','billed')`, outlet).Scan(&open); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"date": d.FromS(), "sales": sales, "bills": bills, "average_bill": avg(sales, bills),
		"top_items": items, "payments": pays, "open_orders": open, "as_of": time.Now().In(ist).Format(time.RFC3339),
	})
}
