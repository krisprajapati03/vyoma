package orders

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5"
)

// CancelSlip is what gets printed when a KOT or a whole order is cancelled.
// It is built by the server from the saved data (who, when, why, which items), never by the browser.
type CancelSlip struct {
	Kind      string     `json:"kind"` // "kot" | "order"
	Outlet    outletInfo `json:"outlet"`
	Label     string     `json:"label"`
	OrderNo   int        `json:"order_no"`
	OrderType string     `json:"order_type"`
	TableName string     `json:"table_name"`
	KotNos    []int      `json:"kot_nos"`
	Items     []ItemView `json:"items"`
	Reason    string     `json:"reason"`
	By        string     `json:"by"`
	At        time.Time  `json:"at"`
}

// cancelledItems returns the lines that are about to be cancelled (call BEFORE they are marked void).
func cancelledItems(ctx context.Context, d dbq, where string, arg string) ([]ItemView, error) {
	rows, err := d.Query(ctx, `
		SELECT id::text, kot_id::text, item_id::text, name, quantity, unit_price, COALESCE(note,''), status, '', outside_gst, weight_g, COALESCE(variant_name,''), modifiers
		FROM pos.order_items WHERE `+where+` AND status='active' ORDER BY created_at, id`, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ItemView{}
	for rows.Next() {
		var it ItemView
		if err := rows.Scan(&it.ID, &it.KotID, &it.ItemID, &it.Name, &it.Qty, &it.UnitPrice, &it.Note, &it.Status, &it.VoidReason, &it.OutsideGST, &it.WeightG, &it.VariantName, &it.Modifiers); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// buildSlip fills in the outlet, the table and the name of the person who cancelled.
func buildSlip(ctx context.Context, d dbq, outletID, orderID, userID, kind, reason string, kotNos []int, items []ItemView) (*CancelSlip, error) {
	s := &CancelSlip{Kind: kind, KotNos: kotNos, Items: items, Reason: reason, At: time.Now()}
	err := d.QueryRow(ctx, `
		SELECT o.order_type, o.order_no, COALESCE(t.name,''),
		       ou.name, COALESCE(ou.address,''), COALESCE(ou.city,''), COALESCE(ou.phone,''),
		       COALESCE(ou.gstin,''), COALESCE(ou.fssai,''), COALESCE(ou.upi_id,'')
		FROM pos.orders o JOIN core.outlets ou ON ou.id=o.outlet_id LEFT JOIN catalog.dining_tables t ON t.id=o.table_id
		WHERE o.id=$1::bigint AND o.outlet_id=$2::bigint`, orderID, outletID).
		Scan(&s.OrderType, &s.OrderNo, &s.TableName, &s.Outlet.Name, &s.Outlet.Address, &s.Outlet.City,
			&s.Outlet.Phone, &s.Outlet.GSTIN, &s.Outlet.FSSAI, &s.Outlet.UPIID)
	if err != nil {
		return nil, err
	}
	s.Label = label(s.OrderType, s.TableName, s.OrderNo)
	_ = d.QueryRow(ctx, `SELECT name FROM core.users WHERE id=$1::bigint`, userID).Scan(&s.By)
	return s, nil
}

// CancelKot cancels ONE wrong KOT (not the whole order), with a reason, and returns a cancel slip to print.
//
//	"new" (the kitchen has not started)  -> the waiter or cashier may cancel it themselves
//	"preparing" / "ready"                -> only someone with order.cancel (cashier, manager, owner) may, the food is already being made
//	"served" / "cancelled" / paid order  -> not possible (remove items from the order in the Admin app if needed)
//
// The kitchen is told at once. If it was the only KOT, the order is cancelled and the table freed.
func (h *Handler) CancelKot(w http.ResponseWriter, r *http.Request) {
	kid, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	reason, ok := reasonOf(w, r)
	if !ok {
		return
	}
	c := claims(r)
	outlet := outletOf(r)

	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())

	var orderID, status string
	var kotNo int
	err = tx.QueryRow(r.Context(), `SELECT order_id::text, status, kot_no FROM pos.kots WHERE id=$1::bigint AND outlet_id=$2::bigint FOR UPDATE`, kid, outlet).
		Scan(&orderID, &status, &kotNo)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, http.StatusNotFound, "KOT not found")
		return
	} else if err != nil {
		httpx.Fail(w, err)
		return
	}
	tableID, ostatus, err := lockOrder(r, tx, orderID)
	if err != nil {
		h.fail(w, err)
		return
	}
	if ostatus != "open" && ostatus != "billed" {
		httpx.Error(w, http.StatusConflict, "this order is already closed")
		return
	}
	switch status {
	case "cancelled":
		httpx.Error(w, http.StatusConflict, "this KOT is already cancelled")
		return
	case "served":
		httpx.Error(w, http.StatusConflict, "this KOT was already served. Ask your manager to remove the items from the order")
		return
	case "preparing", "ready":
		if !c.Has("order.cancel") {
			httpx.Error(w, http.StatusForbidden, "the kitchen has already started this KOT. Only the cashier or manager can cancel it now")
			return
		}
	}

	items, err := cancelledItems(r.Context(), tx, "kot_id::text=$1", kid)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE pos.kots SET status='cancelled', cancelled_by=$2::bigint, cancelled_at=now(), cancel_reason=$3 WHERE id=$1::bigint`,
		kid, c.Subject, reason); err != nil {
		httpx.Fail(w, err)
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE pos.order_items SET status='void', void_reason=$2, voided_by=$3::bigint WHERE kot_id=$1::bigint AND status='active'`,
		kid, "KOT cancelled: "+reason, c.Subject); err != nil {
		httpx.Fail(w, err)
		return
	}
	var left int
	if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM pos.order_items WHERE order_id=$1::bigint AND status='active'`, orderID).Scan(&left); err != nil {
		httpx.Fail(w, err)
		return
	}
	if left == 0 { // nothing left to serve or bill: close the order and free the table
		if err := cancelOrderTx(r, tx, orderID, tableID, "all KOTs cancelled: "+reason); err != nil {
			httpx.Fail(w, err)
			return
		}
	}

	slip, err := buildSlip(r.Context(), tx, outlet, orderID, c.Subject, "kot", reason, []int{kotNo}, items)
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	audit(r.Context(), tx, c.BrandID, outlet, c.Subject, "kot.cancel", "kot", kid, map[string]any{"kot_no": kotNo, "was": status, "reason": reason, "order_id": orderID})
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}

	// the kitchen must know right now, so nobody cooks a cancelled order
	h.N.Send(r.Context(), outlet, []string{"kitchen"}, "kot.cancelled", "KOT cancelled: "+slip.Label, fmt.Sprintf("KOT #%d. %s", kotNo, reason),
		map[string]any{"kot_id": kid, "order_id": orderID})
	h.N.Event(outlet, nil, "kot.updated", map[string]any{"kot_id": kid, "status": "cancelled", "order_id": orderID})
	h.N.Event(outlet, []string{"cashier", "waiter"}, "table.updated", map[string]any{"order_id": orderID})

	ov, err := loadOrder(r.Context(), h.DB, outlet, orderID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	ov.CancelSlip = slip
	httpx.JSON(w, http.StatusOK, ov)
}
