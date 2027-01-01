package reports

import (
	"net/http"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
)

// ======================= staff performance =======================

type staffRow struct {
	UserID       string `json:"user_id"`
	Name         string `json:"name"`
	Orders       int64  `json:"orders"`        // paid orders this user created
	Sales        int64  `json:"sales"`         // bill totals of those orders
	AverageBill  int64  `json:"average_bill"`  // sales / orders
	Discounts    int64  `json:"discounts"`     // discount amount on those bills
	BillsMade    int64  `json:"bills_made"`    // paid bills this user generated (billing counter)
	BilledAmount int64  `json:"billed_amount"` // totals of the bills this user generated
}

func (h *Handler) Staff(w http.ResponseWriter, r *http.Request) {
	d, ok := parseRange(w, r)
	if !ok {
		return
	}
	rows, err := h.DB.Query(r.Context(), `
		WITH o AS (
			SELECT ord.created_by u, count(*) orders, sum(b.grand_total) sales, sum(b.discount_amount) disc
			FROM pos.bills b JOIN pos.orders ord ON ord.id = b.order_id WHERE`+billWhere+`GROUP BY 1),
		g AS (
			SELECT b.generated_by u, count(*) bills, sum(b.grand_total) billed FROM pos.bills b WHERE`+billWhere+`GROUP BY 1)
		SELECT COALESCE(o.u, g.u)::text, COALESCE(us.name, 'Unknown'),
		       COALESCE(o.orders, 0), COALESCE(o.sales, 0), COALESCE(o.disc, 0), COALESCE(g.bills, 0), COALESCE(g.billed, 0)
		FROM o FULL JOIN g ON o.u = g.u
		LEFT JOIN core.users us ON us.id = COALESCE(o.u, g.u)
		ORDER BY COALESCE(o.sales, 0) DESC, COALESCE(g.billed, 0) DESC, 2`, auth.OutletID(r.Context()), d.FromS(), d.ToS())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []staffRow{}
	var tot staffRow
	for rows.Next() {
		var x staffRow
		var uid *string
		if err := rows.Scan(&uid, &x.Name, &x.Orders, &x.Sales, &x.Discounts, &x.BillsMade, &x.BilledAmount); err != nil {
			httpx.Fail(w, err)
			return
		}
		if uid != nil {
			x.UserID = *uid
		} else {
			x.Name = "Not recorded"
		}
		x.AverageBill = avg(x.Sales, x.Orders)
		tot.Orders += x.Orders
		tot.Sales += x.Sales
		tot.Discounts += x.Discounts
		tot.BillsMade += x.BillsMade
		tot.BilledAmount += x.BilledAmount
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		httpx.Fail(w, err)
		return
	}
	tot.Name, tot.AverageBill = "Total", avg(tot.Sales, tot.Orders)
	body := map[string]any{"from": d.FromS(), "to": d.ToS(), "staff": out, "totals": tot}
	reply(w, r, "staff-performance", d, body, func() csvTable {
		t := csvTable{Header: []string{"Staff", "Orders taken", "Sales", "Average bill", "Discounts given on these", "Bills generated", "Amount billed"}}
		for _, x := range append(out, tot) {
			t.Rows = append(t.Rows, []string{txt(x.Name), itoa(x.Orders), rs(x.Sales), rs(x.AverageBill), rs(x.Discounts), itoa(x.BillsMade), rs(x.BilledAmount)})
		}
		return t
	})
}

// ======================= shift / cash =======================

type shiftRow struct {
	ID           string     `json:"id"`
	OpenedBy     string     `json:"opened_by"`
	ClosedBy     string     `json:"closed_by"`
	OpenedAt     time.Time  `json:"opened_at"`
	ClosedAt     *time.Time `json:"closed_at"`
	OpeningCash  int64      `json:"opening_cash"`
	CashSales    int64      `json:"cash_sales"`
	UPISales     int64      `json:"upi_sales"`
	CardSales    int64      `json:"card_sales"`
	OtherSales   int64      `json:"other_sales"`
	ExpectedCash int64      `json:"expected_cash"`
	ClosingCash  *int64     `json:"closing_cash"` // counted, null while the shift is open
	Difference   *int64     `json:"difference"`   // counted - expected
}

func (h *Handler) Shifts(w http.ResponseWriter, r *http.Request) {
	d, ok := parseRange(w, r)
	if !ok {
		return
	}
	rows, err := h.DB.Query(r.Context(), `
		SELECT s.id::text, COALESCE(uo.name, ''), COALESCE(uc.name, ''), s.opened_at, s.closed_at, s.opening_cash, s.closing_cash,
		       COALESCE(sum(p.amount) FILTER (WHERE p.method = 'cash'), 0), COALESCE(sum(p.amount) FILTER (WHERE p.method = 'upi'), 0),
		       COALESCE(sum(p.amount) FILTER (WHERE p.method = 'card'), 0), COALESCE(sum(p.amount) FILTER (WHERE p.method = 'other'), 0)
		FROM pos.shifts s
		LEFT JOIN core.users uo ON uo.id = s.opened_by
		LEFT JOIN core.users uc ON uc.id = s.closed_by
		LEFT JOIN pos.payments p ON p.shift_id = s.id AND EXISTS (SELECT 1 FROM pos.bills b WHERE b.id = p.bill_id AND b.status = 'paid' AND b.deleted_at IS NULL)
		WHERE s.outlet_id = $1::bigint AND (s.opened_at AT TIME ZONE 'Asia/Kolkata')::date BETWEEN $2::date AND $3::date
		GROUP BY s.id, uo.name, uc.name ORDER BY s.opened_at`, auth.OutletID(r.Context()), d.FromS(), d.ToS())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []shiftRow{}
	var cashTotal, diffTotal int64
	for rows.Next() {
		var x shiftRow
		if err := rows.Scan(&x.ID, &x.OpenedBy, &x.ClosedBy, &x.OpenedAt, &x.ClosedAt, &x.OpeningCash, &x.ClosingCash,
			&x.CashSales, &x.UPISales, &x.CardSales, &x.OtherSales); err != nil {
			httpx.Fail(w, err)
			return
		}
		x.ExpectedCash = x.OpeningCash + x.CashSales
		if x.ClosingCash != nil {
			df := *x.ClosingCash - x.ExpectedCash
			x.Difference = &df
			diffTotal += df
		}
		cashTotal += x.CashSales
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		httpx.Fail(w, err)
		return
	}
	body := map[string]any{"from": d.FromS(), "to": d.ToS(), "shifts": out,
		"totals": map[string]int64{"cash_sales": cashTotal, "difference": diffTotal}}
	reply(w, r, "shift-cash", d, body, func() csvTable {
		t := csvTable{Header: []string{"Opened by", "Opened at (IST)", "Closed by", "Closed at (IST)", "Opening cash", "Cash sales", "UPI sales", "Card sales", "Other sales", "Expected cash", "Counted cash", "Difference"}}
		for _, x := range out {
			closed, counted, diff := "Open", "", ""
			if x.ClosedAt != nil {
				closed = x.ClosedAt.In(ist).Format("2006-01-02 15:04")
			}
			if x.ClosingCash != nil {
				counted = rs(*x.ClosingCash)
			}
			if x.Difference != nil {
				diff = rs(*x.Difference)
			}
			t.Rows = append(t.Rows, []string{txt(x.OpenedBy), x.OpenedAt.In(ist).Format("2006-01-02 15:04"), txt(x.ClosedBy), closed,
				rs(x.OpeningCash), rs(x.CashSales), rs(x.UPISales), rs(x.CardSales), rs(x.OtherSales), rs(x.ExpectedCash), counted, diff})
		}
		return t
	})
}

// ======================= discounts =======================

type discountBill struct {
	InvoiceNo string    `json:"invoice_no"`
	PaidAt    time.Time `json:"paid_at"`
	GivenBy   string    `json:"given_by"`
	Type      string    `json:"discount_type"`
	Value     int64     `json:"discount_value"` // basis points for percent, paise for flat
	Amount    int64     `json:"discount_amount"`
	Subtotal  int64     `json:"subtotal"`
	Total     int64     `json:"total"`
}

type discountUser struct {
	Name   string `json:"name"`
	Bills  int64  `json:"bills"`
	Amount int64  `json:"amount"`
}

func (h *Handler) Discounts(w http.ResponseWriter, r *http.Request) {
	d, ok := parseRange(w, r)
	if !ok {
		return
	}
	rows, err := h.DB.Query(r.Context(), `
		SELECT b.invoice_no, b.paid_at, COALESCE(ud.name, ug.name, 'Not recorded'), COALESCE(b.discount_type, ''),
		       b.discount_value, b.discount_amount, b.subtotal, b.grand_total
		FROM pos.bills b
		LEFT JOIN core.users ud ON ud.id = b.discount_by
		LEFT JOIN core.users ug ON ug.id = b.generated_by
		WHERE`+billWhere+`AND b.discount_amount > 0 ORDER BY b.paid_at, b.invoice_no`, auth.OutletID(r.Context()), d.FromS(), d.ToS())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	list := []discountBill{}
	byUser := []discountUser{}
	idx := map[string]int{}
	var total, subtotal int64
	for rows.Next() {
		var x discountBill
		if err := rows.Scan(&x.InvoiceNo, &x.PaidAt, &x.GivenBy, &x.Type, &x.Value, &x.Amount, &x.Subtotal, &x.Total); err != nil {
			httpx.Fail(w, err)
			return
		}
		i, seen := idx[x.GivenBy]
		if !seen {
			i = len(byUser)
			idx[x.GivenBy] = i
			byUser = append(byUser, discountUser{Name: x.GivenBy})
		}
		byUser[i].Bills++
		byUser[i].Amount += x.Amount
		total += x.Amount
		subtotal += x.Subtotal
		list = append(list, x)
	}
	if err := rows.Err(); err != nil {
		httpx.Fail(w, err)
		return
	}
	body := map[string]any{"from": d.FromS(), "to": d.ToS(), "bills": list, "by_user": byUser,
		"totals": map[string]int64{"bills": int64(len(list)), "discount": total, "subtotal": subtotal}}
	reply(w, r, "discounts", d, body, func() csvTable {
		t := csvTable{Header: []string{"Invoice no", "Date (IST)", "Given by", "Discount type", "Discount value", "Discount amount", "Bill subtotal", "Bill total"}}
		for _, x := range list {
			val := rs(x.Value)
			if x.Type == "percent" {
				val = ftoa(float64(x.Value)/100) + "%"
			}
			t.Rows = append(t.Rows, []string{txt(x.InvoiceNo), x.PaidAt.In(ist).Format("2006-01-02 15:04"), txt(x.GivenBy), x.Type, val, rs(x.Amount), rs(x.Subtotal), rs(x.Total)})
		}
		t.Rows = append(t.Rows, []string{"Total", "", "", "", "", rs(total), rs(subtotal), ""})
		return t
	})
}

// ======================= profit =======================

type expenseRow struct {
	Category string `json:"category"`
	Entries  int64  `json:"entries"`
	Amount   int64  `json:"amount"`
}

func (h *Handler) Profit(w http.ResponseWriter, r *http.Request) {
	d, ok := parseRange(w, r)
	if !ok {
		return
	}
	outlet, ctx := auth.OutletID(r.Context()), r.Context()
	var taxable, nonGST, bills int64
	if err := h.DB.QueryRow(ctx, `SELECT count(*), COALESCE(sum(b.taxable_value), 0), COALESCE(sum(b.non_gst_amount), 0) FROM pos.bills b WHERE`+billWhere,
		outlet, d.FromS(), d.ToS()).Scan(&bills, &taxable, &nonGST); err != nil {
		httpx.Fail(w, err)
		return
	}
	// the expenses tables belong to the HR module; tolerate them not being deployed yet
	var have bool
	if err := h.DB.QueryRow(ctx, `SELECT to_regclass('finance.expenses') IS NOT NULL AND to_regclass('finance.expense_categories') IS NOT NULL`).Scan(&have); err != nil {
		httpx.Fail(w, err)
		return
	}
	exp := []expenseRow{}
	var expTotal int64
	if have {
		rows, err := h.DB.Query(ctx, `
			SELECT COALESCE(c.name, 'Uncategorised'), count(*), sum(e.amount)
			FROM finance.expenses e LEFT JOIN finance.expense_categories c ON c.id = e.category_id
			WHERE e.outlet_id = $1::bigint AND e.expense_date BETWEEN $2::date AND $3::date
			GROUP BY 1 ORDER BY 3 DESC, 1`, outlet, d.FromS(), d.ToS())
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var x expenseRow
			if err := rows.Scan(&x.Category, &x.Entries, &x.Amount); err != nil {
				httpx.Fail(w, err)
				return
			}
			expTotal += x.Amount
			exp = append(exp, x)
		}
		if err := rows.Err(); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	net := taxable + nonGST
	profit := net - expTotal
	var margin *float64
	if net > 0 {
		m := share(profit, net)
		margin = &m
	}
	body := map[string]any{
		"from": d.FromS(), "to": d.ToS(), "bills": bills, "taxable_sales": taxable, "non_gst_sales": nonGST,
		"net_sales": net, "expenses": exp, "expenses_total": expTotal, "profit": profit, "margin_pct": margin,
		"expenses_available": have,
	}
	reply(w, r, "profit", d, body, func() csvTable {
		t := csvTable{Header: []string{"Line", "Amount"}}
		t.Rows = append(t.Rows, []string{"Sales, taxable value (ex-GST)", rs(taxable)}, []string{"Sales, non-GST items", rs(nonGST)}, []string{"Net sales", rs(net)})
		for _, x := range exp {
			t.Rows = append(t.Rows, []string{"Expense: " + txt(x.Category), rs(-x.Amount)})
		}
		t.Rows = append(t.Rows, []string{"Total expenses", rs(-expTotal)}, []string{"Profit", rs(profit)})
		return t
	})
}
