package reports

import (
	"net/http"
	"strings"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
)

// "Daily bills": every paid bill of the period, day by day, with how much of each bill was paid in CASH and how much
// ONLINE (UPI, card, other: anything that is not cash). A filter shows only the bills that took cash, or only those that
// took online money. A bill paid with both (split) appears in both filters, each time with its own part.

// pmCTE sums the cash and the online part of every paid bill in the range (uses the same $1..$3 as billWhere).
const pmCTE = `WITH pm AS (
	SELECT p.bill_id,
	       COALESCE(sum(p.amount) FILTER (WHERE p.method = 'cash'), 0) AS cash,
	       COALESCE(sum(p.amount) FILTER (WHERE p.method <> 'cash'), 0) AS online
	FROM pos.payments p JOIN pos.bills b ON b.id = p.bill_id
	WHERE` + billWhere + `GROUP BY p.bill_id)`

// modeWhere keeps only the bills that have a cash part / an online part ($4 = all | cash | online).
const modeWhere = ` AND ($4 = 'all' OR ($4 = 'cash' AND COALESCE(pm.cash,0) > 0) OR ($4 = 'online' AND COALESCE(pm.online,0) > 0)) `

type regDay struct {
	Date   string `json:"date"`
	Bills  int64  `json:"bills"`
	Cash   int64  `json:"cash"`
	Online int64  `json:"online"`
	Total  int64  `json:"total"`
}

type regMethod struct {
	Method string `json:"method"`
	Amount int64  `json:"amount"`
}

type regBill struct {
	ID      string      `json:"id"`
	Invoice string      `json:"invoice_no"`
	PaidAt  time.Time   `json:"paid_at"`
	Date    string      `json:"date"`
	Label   string      `json:"label"`
	Items   string      `json:"items"`
	Cash    int64       `json:"cash"`
	Online  int64       `json:"online"`
	Total   int64       `json:"total"`
	Shown   int64       `json:"shown"` // the part that matches the chosen filter
	Methods []regMethod `json:"methods"`
}

var methodNames = map[string]string{"cash": "Cash", "upi": "UPI", "card": "Card", "other": "Other"}

func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	d, ok := parseRange(w, r)
	if !ok {
		return
	}
	mode := r.URL.Query().Get("mode")
	if mode == "" {
		mode = "all"
	}
	if mode != "all" && mode != "cash" && mode != "online" {
		httpx.Error(w, http.StatusBadRequest, "mode must be all, cash or online")
		return
	}
	outlet := auth.OutletID(r.Context())

	// ---- one row per day (always the full picture: cash and online side by side)
	drows, err := h.DB.Query(r.Context(), pmCTE+`
		SELECT (b.paid_at AT TIME ZONE 'Asia/Kolkata')::date, count(*),
		       COALESCE(sum(pm.cash),0), COALESCE(sum(pm.online),0), COALESCE(sum(b.grand_total),0)
		FROM pos.bills b LEFT JOIN pm ON pm.bill_id = b.id
		WHERE`+billWhere+`GROUP BY 1 ORDER BY 1`, outlet, d.FromS(), d.ToS())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	days := []regDay{}
	var tot regDay
	for drows.Next() {
		var x regDay
		var day time.Time
		if err := drows.Scan(&day, &x.Bills, &x.Cash, &x.Online, &x.Total); err != nil {
			drows.Close()
			httpx.Fail(w, err)
			return
		}
		x.Date = day.Format(dateLayout)
		days = append(days, x)
		tot.Bills += x.Bills
		tot.Cash += x.Cash
		tot.Online += x.Online
		tot.Total += x.Total
	}
	drows.Close()

	// ---- how many bills match the filter, and the money in that filter
	var matchedBills, matchedAmount int64
	if err := h.DB.QueryRow(r.Context(), pmCTE+`
		SELECT count(*), COALESCE(sum(CASE $4 WHEN 'cash' THEN pm.cash WHEN 'online' THEN pm.online ELSE b.grand_total END), 0)
		FROM pos.bills b LEFT JOIN pm ON pm.bill_id = b.id
		WHERE`+billWhere+modeWhere, outlet, d.FromS(), d.ToS(), mode).Scan(&matchedBills, &matchedAmount); err != nil {
		httpx.Fail(w, err)
		return
	}

	// ---- the bills themselves (the screen shows the first 2000, the CSV has everything)
	limit := 2000
	if wantsCSV(r) {
		limit = 50000
	}
	brows, err := h.DB.Query(r.Context(), pmCTE+`
		SELECT b.id::text, b.invoice_no, b.paid_at, (b.paid_at AT TIME ZONE 'Asia/Kolkata')::date,
		       CASE o.order_type WHEN 'dine_in' THEN 'Table ' || COALESCE(t.name, '?')
		                         WHEN 'takeaway' THEN 'Takeaway #' || o.order_no ELSE 'Delivery #' || o.order_no END,
		       COALESCE((SELECT string_agg(
		            CASE WHEN oi.weight_g IS NOT NULL
		                 THEN CASE WHEN oi.weight_g >= 1000 THEN trim(trailing '.' FROM trim(trailing '0' FROM round(oi.weight_g / 1000.0, 3)::text)) || ' kg' ELSE oi.weight_g::text || ' g' END
		                 ELSE oi.quantity::text || ' x' END || ' ' || oi.name, ', ' ORDER BY oi.created_at, oi.id)
		          FROM pos.order_items oi WHERE oi.order_id = b.order_id AND oi.status = 'active'), ''),
		       COALESCE(pm.cash,0), COALESCE(pm.online,0), b.grand_total,
		       CASE $4 WHEN 'cash' THEN COALESCE(pm.cash,0) WHEN 'online' THEN COALESCE(pm.online,0) ELSE b.grand_total END,
		       COALESCE((SELECT jsonb_agg(jsonb_build_object('method', p.method, 'amount', p.amount) ORDER BY p.created_at)
		                 FROM pos.payments p WHERE p.bill_id = b.id), '[]'::jsonb)
		FROM pos.bills b JOIN pos.orders o ON o.id = b.order_id LEFT JOIN catalog.dining_tables t ON t.id = o.table_id
		LEFT JOIN pm ON pm.bill_id = b.id
		WHERE`+billWhere+modeWhere+`ORDER BY b.paid_at, b.id LIMIT $5`, outlet, d.FromS(), d.ToS(), mode, limit)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer brows.Close()
	bills := []regBill{}
	for brows.Next() {
		var x regBill
		var day time.Time
		if err := brows.Scan(&x.ID, &x.Invoice, &x.PaidAt, &day, &x.Label, &x.Items, &x.Cash, &x.Online, &x.Total, &x.Shown, &x.Methods); err != nil {
			httpx.Fail(w, err)
			return
		}
		x.Date = day.Format(dateLayout)
		bills = append(bills, x)
	}

	body := map[string]any{
		"from": d.FromS(), "to": d.ToS(), "mode": mode,
		"totals":  tot,
		"days":    days,
		"matched": map[string]int64{"bills": matchedBills, "amount": matchedAmount},
		"bills":   bills, "truncated": matchedBills > int64(len(bills)),
	}
	reply(w, r, "daily-bills-"+mode, d, body, func() csvTable {
		t := csvTable{Header: []string{"Date", "Time", "Invoice", "Order", "Items", "Paid by", "Cash", "Online", "Bill total"}}
		var c, o, tt int64
		for _, b := range bills {
			parts := make([]string, 0, len(b.Methods))
			for _, m := range b.Methods {
				name := methodNames[m.Method]
				if name == "" {
					name = m.Method
				}
				parts = append(parts, name+" "+rs(m.Amount))
			}
			t.Rows = append(t.Rows, []string{
				b.Date, b.PaidAt.In(ist).Format("15:04"), b.Invoice, txt(b.Label), txt(b.Items), strings.Join(parts, " + "),
				rs(b.Cash), rs(b.Online), rs(b.Total),
			})
			c += b.Cash
			o += b.Online
			tt += b.Total
		}
		t.Rows = append(t.Rows, []string{"Total", "", itoa(int64(len(bills))) + " bills", "", "", "", rs(c), rs(o), rs(tt)})
		return t
	})
}
