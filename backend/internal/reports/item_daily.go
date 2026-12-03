package reports

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5"
)

// kgText prints grams as kilograms without trailing zeros: 750 -> "0.75", 2000 -> "2".
func kgText(g int64) string {
	return strings.TrimRight(strings.TrimRight(strconv.FormatFloat(float64(g)/1000, 'f', 3, 64), "0"), ".")
}

type itemDay struct {
	Date    string `json:"date"`
	Qty     int64  `json:"qty"`
	WeightG int64  `json:"weight_g"`
	Bills   int64  `json:"bills"`
	Amount  int64  `json:"amount"`
}

// ItemDaily: how much of ONE item was sold on each day of the period (?item_id=...).
func (h *Handler) ItemDaily(w http.ResponseWriter, r *http.Request) {
	d, ok := parseRange(w, r)
	if !ok {
		return
	}
	itemID := r.URL.Query().Get("item_id")
	if !httpx.IsID(itemID) {
		httpx.Error(w, http.StatusBadRequest, "choose an item")
		return
	}
	c := auth.FromContext(r.Context())
	outlet := auth.OutletID(r.Context())

	var name, soldBy string
	err := h.DB.QueryRow(r.Context(), `SELECT name, sold_by FROM catalog.items WHERE id=$1::bigint AND brand_id=$2::bigint`, itemID, c.BrandID).Scan(&name, &soldBy)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, http.StatusNotFound, "item not found")
		return
	} else if err != nil {
		httpx.Fail(w, err)
		return
	}

	rows, err := h.DB.Query(r.Context(), `
		SELECT (b.paid_at AT TIME ZONE 'Asia/Kolkata')::date,
		       COALESCE(sum(oi.quantity), 0),
		       COALESCE(sum(CASE WHEN $5 = 'weight' THEN COALESCE(oi.weight_g, oi.quantity * 1000) ELSE 0 END), 0),
		       count(DISTINCT b.id),
		       COALESCE(sum((oi.unit_price + oi.modifiers_total) * oi.quantity), 0)
		FROM pos.bills b JOIN pos.order_items oi ON oi.order_id = b.order_id AND oi.status = 'active'
		WHERE`+billWhere+`AND oi.item_id = $4::bigint GROUP BY 1 ORDER BY 1`, outlet, d.FromS(), d.ToS(), itemID, soldBy)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	days := []itemDay{}
	var tot itemDay
	for rows.Next() {
		var x itemDay
		var day time.Time
		if err := rows.Scan(&day, &x.Qty, &x.WeightG, &x.Bills, &x.Amount); err != nil {
			httpx.Fail(w, err)
			return
		}
		x.Date = day.Format(dateLayout)
		days = append(days, x)
		tot.Qty += x.Qty
		tot.WeightG += x.WeightG
		tot.Bills += x.Bills
		tot.Amount += x.Amount
	}
	body := map[string]any{"from": d.FromS(), "to": d.ToS(), "item_id": itemID, "item": name, "sold_by": soldBy, "days": days, "totals": tot}
	reply(w, r, "item-daily", d, body, func() csvTable {
		t := csvTable{Header: []string{"Date", "Item", "Qty (pieces)", "Weight (kg)", "Bills", "Amount"}}
		for _, x := range days {
			pieces, kg := itoa(x.Qty), ""
			if soldBy == "weight" {
				pieces, kg = "", kgText(x.WeightG)
			}
			t.Rows = append(t.Rows, []string{x.Date, txt(name), pieces, kg, itoa(x.Bills), rs(x.Amount)})
		}
		pieces, kg := itoa(tot.Qty), ""
		if soldBy == "weight" {
			pieces, kg = "", kgText(tot.WeightG)
		}
		t.Rows = append(t.Rows, []string{"Total", txt(name), pieces, kg, itoa(tot.Bills), rs(tot.Amount)})
		return t
	})
}
