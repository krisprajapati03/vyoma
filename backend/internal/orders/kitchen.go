package orders

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/crew/online-pos/backend/internal/push"
	"github.com/jackc/pgx/v5"
)

type Ticket struct {
	ID        string     `json:"id"`
	No        int        `json:"no"`
	Status    string     `json:"status"`
	Source    string     `json:"source"`
	OrderID   string     `json:"order_id"`
	Label     string     `json:"label"`
	OrderType string     `json:"order_type"`
	CreatedAt time.Time  `json:"created_at"`
	Paid      bool       `json:"paid"` // pay-first QR order: nobody bills it later, so the kitchen may hand it over
	Items     []ItemView `json:"items"`
}

// Tickets lists the KOTs the kitchen (and the waiters) must act on. ?pending=1 lists QR orders waiting for approval.
func (h *Handler) Tickets(w http.ResponseWriter, r *http.Request) {
	statuses := []string{"new", "preparing", "ready"}
	if r.URL.Query().Get("pending") == "1" {
		if !claims(r).Has("qr.approve") {
			httpx.Error(w, http.StatusForbidden, "you do not have permission")
			return
		}
		statuses = []string{"pending_approval"}
	}
	rows, err := h.DB.Query(r.Context(), `
		SELECT k.id::text, k.kot_no, k.status, k.source, k.order_id::text, o.order_type, o.order_no, COALESCE(t.name,''), k.created_at, o.status='paid'
		FROM pos.kots k JOIN pos.orders o ON o.id=k.order_id LEFT JOIN catalog.dining_tables t ON t.id=o.table_id
		WHERE k.outlet_id=$1::bigint AND k.status = ANY($2) ORDER BY k.created_at`, outletOf(r), statuses)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	out := []Ticket{}
	idx := map[string]int{}
	ids := []string{}
	for rows.Next() {
		var t Ticket
		var otype, tname string
		var no int
		if err := rows.Scan(&t.ID, &t.No, &t.Status, &t.Source, &t.OrderID, &otype, &no, &tname, &t.CreatedAt, &t.Paid); err != nil {
			rows.Close()
			httpx.Fail(w, err)
			return
		}
		t.Label = label(otype, tname, no)
		t.OrderType = otype
		t.Items = []ItemView{}
		idx[t.ID] = len(out)
		ids = append(ids, t.ID)
		out = append(out, t)
	}
	rows.Close()
	if len(ids) > 0 {
		irows, err := h.DB.Query(r.Context(), `
			SELECT id::text, kot_id::text, item_id::text, name, quantity, unit_price, COALESCE(note,''), status, COALESCE(void_reason,''), outside_gst, weight_g, COALESCE(variant_name,''), modifiers
			FROM pos.order_items WHERE kot_id::text = ANY($1) ORDER BY created_at, id`, ids)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		defer irows.Close()
		for irows.Next() {
			var it ItemView
			if err := irows.Scan(&it.ID, &it.KotID, &it.ItemID, &it.Name, &it.Qty, &it.UnitPrice, &it.Note, &it.Status, &it.VoidReason, &it.OutsideGST, &it.WeightG, &it.VariantName, &it.Modifiers); err != nil {
				httpx.Fail(w, err)
				return
			}
			if it.KotID != nil {
				if i, ok := idx[*it.KotID]; ok {
					out[i].Items = append(out[i].Items, it)
				}
			}
		}
	}
	httpx.JSON(w, http.StatusOK, out)
}

// allowed next steps: the kitchen cooks, the floor (waiter / cashier) serves.
var kitchenMoves = map[string][]string{"new": {"preparing", "ready"}, "preparing": {"ready", "new"}, "ready": {"preparing"}}
var floorMoves = map[string][]string{"ready": {"served"}}

func canMove(moves map[string][]string, from, to string) bool {
	for _, t := range moves[from] {
		if t == to {
			return true
		}
	}
	return false
}

// KotStatus moves a ticket along: new -> preparing -> ready -> served.
func (h *Handler) KotStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Status string `json:"status"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	c := claims(r)
	outlet := outletOf(r)
	var from, orderID, source string
	var kotNo int
	var device *string
	var paid bool
	err := h.DB.QueryRow(r.Context(), `SELECT k.status, k.order_id::text, k.kot_no, k.source, k.device_session_id::text, o.status='paid'
		FROM pos.kots k JOIN pos.orders o ON o.id=k.order_id WHERE k.id=$1::bigint AND k.outlet_id=$2::bigint`, id, outlet).Scan(&from, &orderID, &kotNo, &source, &device, &paid)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, http.StatusNotFound, "ticket not found")
		return
	} else if err != nil {
		httpx.Fail(w, err)
		return
	}
	allowed := (c.Has("kitchen.view") && canMove(kitchenMoves, from, in.Status)) ||
		((c.Has("order.create") || paid && c.Has("kitchen.view")) && canMove(floorMoves, from, in.Status))
	if !allowed {
		httpx.Error(w, http.StatusConflict, fmt.Sprintf("a ticket that is %q cannot be changed to %q by you", from, in.Status))
		return
	}
	tag, err := h.DB.Exec(r.Context(), `
		UPDATE pos.kots SET status=$2,
		       ready_at  = CASE WHEN $2='ready'  THEN now() ELSE ready_at END,
		       served_at = CASE WHEN $2='served' THEN now() ELSE served_at END
		WHERE id=$1::bigint AND status=$3`, id, in.Status, from)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusConflict, "someone just changed this ticket")
		return
	}
	h.N.Event(outlet, nil, "kot.updated", map[string]any{"kot_id": id, "status": in.Status, "order_id": orderID})
	if in.Status == "ready" {
		var lbl string
		var otype, tname string
		var no int
		_ = h.DB.QueryRow(r.Context(), `SELECT o.order_type, o.order_no, COALESCE(t.name,'') FROM pos.orders o LEFT JOIN catalog.dining_tables t ON t.id=o.table_id WHERE o.id=$1::bigint`, orderID).Scan(&otype, &no, &tname)
		lbl = label(otype, tname, no)
		audience := []string{"waiter", "cashier"}
		if source == "qr" { // ordered from a phone: the manager follows these too, and the guest's phone rings
			audience = append(audience, "manager", "owner")
			if device != nil {
				h.tellGuestReady(r, *device, id, kotNo, lbl)
			}
		}
		h.N.Send(r.Context(), outlet, audience, "kot.ready", "Order ready: "+lbl, fmt.Sprintf("KOT #%d is ready to serve", kotNo),
			map[string]any{"kot_id": id, "order_id": orderID})
	}
	w.WriteHeader(http.StatusNoContent)
}

// tellGuestReady sends "your order is ready" to the phone that placed the order (if the guest allowed it).
func (h *Handler) tellGuestReady(r *http.Request, deviceID, kotID string, kotNo int, lbl string) {
	if h.N.Push == nil {
		return
	}
	var outlet, token string
	if err := h.DB.QueryRow(r.Context(), `
		SELECT o.name, t.qr_token FROM qr.device_sessions d JOIN qr.table_sessions s ON s.id=d.session_id
		JOIN catalog.dining_tables t ON t.id=s.table_id JOIN core.outlets o ON o.id=s.outlet_id WHERE d.id=$1::bigint`, deviceID).Scan(&outlet, &token); err != nil {
		return
	}
	h.N.Push.ToGuest(deviceID, push.Message{Title: "Your order is ready", Body: fmt.Sprintf("%s: order #%d for %s is ready", outlet, kotNo, lbl),
		URL: "/t/" + token, Tag: "kot-" + kotID})
}

// ApproveKot lets staff accept a QR customer's order: it then goes to the kitchen.
func (h *Handler) ApproveKot(w http.ResponseWriter, r *http.Request) {
	h.decideKot(w, r, true)
}

func (h *Handler) RejectKot(w http.ResponseWriter, r *http.Request) {
	h.decideKot(w, r, false)
}

func (h *Handler) decideKot(w http.ResponseWriter, r *http.Request, approve bool) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	outlet := outletOf(r)
	c := claims(r)
	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	var orderID string
	var kotNo int
	err = tx.QueryRow(r.Context(), `SELECT order_id::text, kot_no FROM pos.kots WHERE id=$1::bigint AND outlet_id=$2::bigint AND status='pending_approval' FOR UPDATE`, id, outlet).Scan(&orderID, &kotNo)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, http.StatusConflict, "this order was already handled")
		return
	} else if err != nil {
		httpx.Fail(w, err)
		return
	}
	var items int
	if approve {
		_, err = tx.Exec(r.Context(), `UPDATE pos.kots SET status='new' WHERE id=$1::bigint`, id)
		_ = tx.QueryRow(r.Context(), `SELECT COALESCE(sum(quantity),0) FROM pos.order_items WHERE kot_id=$1::bigint AND status='active'`, id).Scan(&items)
	} else {
		if _, err = tx.Exec(r.Context(), `UPDATE pos.kots SET status='cancelled' WHERE id=$1::bigint`, id); err == nil {
			_, err = tx.Exec(r.Context(), `UPDATE pos.order_items SET status='void', void_reason='declined by staff', voided_by=$2::bigint WHERE kot_id=$1::bigint AND status='active'`, id, c.Subject)
		}
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	// a declined first order leaves an empty order behind: close it but keep the table for the seated guests
	if !approve {
		var left int
		_ = tx.QueryRow(r.Context(), `SELECT count(*) FROM pos.order_items WHERE order_id=$1::bigint AND status='active'`, orderID).Scan(&left)
		if left == 0 {
			_, _ = tx.Exec(r.Context(), `UPDATE pos.orders SET status='cancelled', closed_at=now(), notes=COALESCE(notes||E'\n','')||'order declined' WHERE id=$1::bigint AND status='open'`, orderID)
		}
	}
	audit(r.Context(), tx, c.BrandID, outlet, c.Subject, map[bool]string{true: "qr.order_approved", false: "qr.order_declined"}[approve], "kot", id, nil)
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	if approve {
		var otype, tname string
		var no int
		_ = h.DB.QueryRow(r.Context(), `SELECT o.order_type, o.order_no, COALESCE(t.name,'') FROM pos.orders o LEFT JOIN catalog.dining_tables t ON t.id=o.table_id WHERE o.id=$1::bigint`, orderID).Scan(&otype, &no, &tname)
		h.NotifyKOT(r, outlet, &KOTResult{OrderID: orderID, KotID: id, Label: label(otype, tname, no), KotNo: kotNo, ItemCount: items})
	}
	h.N.Event(outlet, nil, "kot.updated", map[string]any{"kot_id": id, "order_id": orderID})
	h.N.Event(outlet, []string{"cashier", "waiter"}, "table.updated", map[string]any{"order_id": orderID})
	w.WriteHeader(http.StatusNoContent)
}
