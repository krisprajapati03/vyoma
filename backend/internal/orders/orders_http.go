package orders

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5"
)

// fail answers with the user's mistake (if it is one) or a clean server error.
func (h *Handler) fail(w http.ResponseWriter, err error) {
	if ue, ok := asUserError(err); ok {
		httpx.Error(w, ue.Status, ue.Msg)
		return
	}
	httpx.Fail(w, err)
}

func claims(r *http.Request) *auth.Claims { return auth.FromContext(r.Context()) }
func outletOf(r *http.Request) string     { return auth.OutletID(r.Context()) }

// ======================= send KOT =======================

type sendIn struct {
	TableID       *string   `json:"table_id"`
	OrderType     string    `json:"order_type"`
	OrderID       string    `json:"order_id"` // takeaway / delivery: add to this open order
	CustomerName  string    `json:"customer_name"`
	CustomerPhone string    `json:"customer_phone"`
	Items         []ItemReq `json:"items"`
}

// Send creates a KOT. The table is chosen FIRST by the user; items are priced from the database.
func (h *Handler) Send(w http.ResponseWriter, r *http.Request) {
	var in sendIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	c := claims(r)
	outlet := outletOf(r)
	if err := validateItems(in.Items, 100, 99); err != nil {
		h.fail(w, err)
		return
	}
	if in.TableID != nil {
		if !httpx.IsID(*in.TableID) {
			httpx.Error(w, http.StatusBadRequest, "choose a table")
			return
		}
		in.OrderType = "dine_in"
	} else if in.OrderType != "takeaway" && in.OrderType != "delivery" {
		httpx.Error(w, http.StatusBadRequest, "choose a table, takeaway or delivery")
		return
	}
	if in.OrderID != "" && !httpx.IsID(in.OrderID) {
		httpx.Error(w, http.StatusBadRequest, "invalid order")
		return
	}
	source := "pos"
	if c.Role == "waiter" {
		source = "waiter"
	}

	// Admin switch (outlets.takeaway_direct): takeaway is billed directly. The KOT is kept for the records
	// but is already "served" and never reaches the kitchen.
	direct := false
	if in.OrderType == "takeaway" {
		_ = h.DB.QueryRow(r.Context(), `SELECT takeaway_direct FROM core.outlets WHERE id=$1::bigint`, outlet).Scan(&direct)
	}
	kotStatus := "new"
	if direct {
		kotStatus = "served"
	}

	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	res, err := CreateKOT(r.Context(), tx, KOTParams{
		OutletID: outlet, BrandID: c.BrandID, TableID: in.TableID, OrderType: in.OrderType,
		OrderSource: source, KotSource: "staff", KotStatus: kotStatus, UserID: &c.Subject,
		AllowWeight: true, ExistingOrderID: in.OrderID, CustomerName: strings.TrimSpace(in.CustomerName), CustomerPhone: strings.TrimSpace(in.CustomerPhone),
		Items: in.Items,
	})
	if err != nil {
		h.fail(w, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	if direct { // no kitchen ticket; only the floor screens refresh
		h.N.Event(outlet, []string{"cashier", "waiter"}, "table.updated", map[string]any{"table_id": in.TableID, "order_id": res.OrderID})
	} else {
		h.afterKOT(r, outlet, res, in.TableID)
	}
	ov, err := loadOrder(r.Context(), h.DB, outlet, res.OrderID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, ov)
}

// afterKOT tells the kitchen and the floor.
func (h *Handler) afterKOT(r *http.Request, outlet string, res *KOTResult, tableID *string) {
	h.NotifyKOT(r, outlet, res)
	h.N.Event(outlet, []string{"cashier", "waiter"}, "table.updated", map[string]any{"table_id": tableID, "order_id": res.OrderID})
}

// NotifyKOT is also used by QR auto-accept.
func (h *Handler) NotifyKOT(r *http.Request, outlet string, res *KOTResult) {
	h.N.Send(r.Context(), outlet, []string{"kitchen"}, "kot.new",
		"New order: "+res.Label, fmt.Sprintf("KOT #%d, %d item(s)", res.KotNo, res.ItemCount),
		map[string]any{"kot_id": res.KotID, "order_id": res.OrderID})
}

// ======================= read orders =======================

// TableOrder returns the open order of a table, or {"order": null}.
func (h *Handler) TableOrder(w http.ResponseWriter, r *http.Request) {
	tid, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var oid string
	err := h.DB.QueryRow(r.Context(), `
		SELECT o.id::text FROM pos.orders o JOIN catalog.dining_tables t ON t.id=o.table_id
		WHERE t.id=$1::bigint AND t.outlet_id=$2::bigint AND o.status IN ('open','billed') ORDER BY o.created_at LIMIT 1`,
		tid, outletOf(r)).Scan(&oid)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.JSON(w, http.StatusOK, map[string]any{"order": nil})
		return
	} else if err != nil {
		httpx.Fail(w, err)
		return
	}
	ov, err := loadOrder(r.Context(), h.DB, outletOf(r), oid)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"order": ov})
}

func (h *Handler) GetOrder(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	ov, err := loadOrder(r.Context(), h.DB, outletOf(r), id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, ov)
}

type activeRow struct {
	OrderID       string    `json:"order_id"`
	TableID       *string   `json:"table_id"`
	Label         string    `json:"label"`
	Type          string    `json:"order_type"`
	Status        string    `json:"status"`
	Items         int       `json:"items"`
	Amount        int64     `json:"amount"`
	CreatedAt     time.Time `json:"created_at"`
	BillRequested bool      `json:"bill_requested"`
	ReadyKots     int       `json:"ready_kots"`
	PendingQR     int       `json:"pending_qr"`
	CookingKots   int       `json:"cooking_kots"` // sent to the kitchen, not ready yet
	BillID        *string   `json:"bill_id"`      // the unpaid bill if one exists (a reprint keeps its discount)
}

// Active lists every open order of the outlet (tables screen, takeaway and delivery tabs).
func (h *Handler) Active(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.Query(r.Context(), `
		SELECT o.id::text, o.table_id::text, o.order_type, o.order_no, COALESCE(t.name,''), o.status, o.created_at,
		       o.bill_requested_at IS NOT NULL,
		       COALESCE((SELECT sum(quantity) FROM pos.order_items i WHERE i.order_id=o.id AND i.status='active'),0),
		       COALESCE((SELECT sum(quantity*unit_price) FROM pos.order_items i WHERE i.order_id=o.id AND i.status='active'),0),
		       (SELECT count(*) FROM pos.kots k WHERE k.order_id=o.id AND k.status='ready'),
		       (SELECT count(*) FROM pos.kots k WHERE k.order_id=o.id AND k.status='pending_approval'),
		       (SELECT count(*) FROM pos.kots k WHERE k.order_id=o.id AND k.status IN ('new','preparing')),
		       (SELECT b.id::text FROM pos.bills b WHERE b.order_id=o.id AND b.status='unpaid' AND b.deleted_at IS NULL LIMIT 1)
		FROM pos.orders o LEFT JOIN catalog.dining_tables t ON t.id=o.table_id
		WHERE o.outlet_id=$1::bigint AND o.status IN ('open','billed') ORDER BY o.created_at`, outletOf(r))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []activeRow{}
	for rows.Next() {
		var a activeRow
		var tname string
		var no int
		if err := rows.Scan(&a.OrderID, &a.TableID, &a.Type, &no, &tname, &a.Status, &a.CreatedAt, &a.BillRequested,
			&a.Items, &a.Amount, &a.ReadyKots, &a.PendingQR, &a.CookingKots, &a.BillID); err != nil {
			httpx.Fail(w, err)
			return
		}
		a.Label = label(a.Type, tname, no)
		out = append(out, a)
	}
	httpx.JSON(w, http.StatusOK, out)
}

type listRow struct {
	ID          string    `json:"id"`
	Label       string    `json:"label"`
	Type        string    `json:"order_type"`
	Source      string    `json:"source"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	Invoice     string    `json:"invoice_no"`
	Total       int64     `json:"total"`
	Items       int       `json:"items"`
	By          string    `json:"created_by"`
	BillID      string    `json:"bill_id,omitempty"`
	BillSeqNo   *int      `json:"bill_seq_no,omitempty"`
	BillDeleted bool      `json:"bill_deleted"`
}

// parseAmountRange parses optional paise bounds from query params; "" means no bound. ok is false
// only when a non-empty value isn't a valid non-negative whole number.
func parseAmountRange(minStr, maxStr string) (minAmt, maxAmt *int64, ok bool) {
	parse := func(s string) (*int64, bool) {
		if s == "" {
			return nil, true
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 0 {
			return nil, false
		}
		return &n, true
	}
	var okMin, okMax bool
	minAmt, okMin = parse(minStr)
	maxAmt, okMax = parse(maxStr)
	return minAmt, maxAmt, okMin && okMax
}

// List is the manager's order history (Admin app): every order of the outlet, newest first, no date
// filter - paged 50 at a time. Other filters: status, q (invoice / table / order #), type (dine_in /
// takeaway / delivery / qr), staff (a created_by name), min_amount / max_amount (paise), page (1-based).
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	status := q.Get("status")
	if status != "" && status != "open" && status != "billed" && status != "paid" && status != "cancelled" {
		httpx.Error(w, http.StatusBadRequest, "invalid status")
		return
	}
	search := strings.TrimSpace(q.Get("q"))
	orderType := q.Get("type")
	staff := strings.TrimSpace(q.Get("staff"))
	minAmt, maxAmt, ok := parseAmountRange(q.Get("min_amount"), q.Get("max_amount"))
	if !ok {
		httpx.Error(w, http.StatusBadRequest, "min_amount / max_amount must be whole numbers of paise")
		return
	}
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	const pageSize = 50
	outlet := outletOf(r)

	const filterSQL = `
		  AND ($2 = '' OR o.status = $2)
		  AND ($3 = '' OR b.invoice_no ILIKE '%'||$3||'%' OR t.name ILIKE '%'||$3||'%' OR o.order_no::text = $3)
		  AND ($4 = '' OR (CASE WHEN o.source = 'qr' THEN 'qr' ELSE o.order_type END) = $4)
		  AND ($5 = '' OR u.name = $5)
		  AND ($6::bigint IS NULL OR COALESCE(b.grand_total, COALESCE((SELECT sum(quantity*unit_price) FROM pos.order_items i WHERE i.order_id=o.id AND i.status='active'),0)) >= $6::bigint)
		  AND ($7::bigint IS NULL OR COALESCE(b.grand_total, COALESCE((SELECT sum(quantity*unit_price) FROM pos.order_items i WHERE i.order_id=o.id AND i.status='active'),0)) <= $7::bigint)`
	args := []any{outlet, status, search, orderType, staff, minAmt, maxAmt}

	var total int
	if err := h.DB.QueryRow(r.Context(), `
		SELECT count(*)
		FROM pos.orders o
		LEFT JOIN catalog.dining_tables t ON t.id=o.table_id
		LEFT JOIN LATERAL (
			SELECT invoice_no, grand_total FROM pos.bills WHERE order_id=o.id AND status <> 'void' ORDER BY created_at DESC LIMIT 1
		) b ON true
		LEFT JOIN core.users u ON u.id=o.created_by
		WHERE o.outlet_id=$1::bigint`+filterSQL, args...).Scan(&total); err != nil {
		httpx.Fail(w, err)
		return
	}

	rows, err := h.DB.Query(r.Context(), `
		SELECT o.id::text, o.order_type, o.order_no, COALESCE(t.name,''), o.source, o.status, o.created_at,
		       COALESCE(b.invoice_no,''), COALESCE(b.grand_total, COALESCE((SELECT sum(quantity*unit_price) FROM pos.order_items i WHERE i.order_id=o.id AND i.status='active'),0)),
		       COALESCE((SELECT sum(quantity) FROM pos.order_items i WHERE i.order_id=o.id AND i.status='active'),0),
		       COALESCE(u.name,''), COALESCE(b.id::text,''), b.bill_seq_no, COALESCE(b.deleted_at IS NOT NULL, false)
		FROM pos.orders o
		LEFT JOIN catalog.dining_tables t ON t.id=o.table_id
		-- the order's newest non-void bill, whether it was later deleted or not (history keeps showing it)
		LEFT JOIN LATERAL (
			SELECT id, invoice_no, grand_total, bill_seq_no, deleted_at FROM pos.bills
			WHERE order_id=o.id AND status <> 'void' ORDER BY created_at DESC LIMIT 1
		) b ON true
		LEFT JOIN core.users u ON u.id=o.created_by
		WHERE o.outlet_id=$1::bigint`+filterSQL+`
		ORDER BY o.created_at DESC LIMIT $8 OFFSET $9`,
		append(args, pageSize, (page-1)*pageSize)...)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []listRow{}
	for rows.Next() {
		var l listRow
		var tname string
		var no int
		if err := rows.Scan(&l.ID, &l.Type, &no, &tname, &l.Source, &l.Status, &l.CreatedAt, &l.Invoice, &l.Total, &l.Items, &l.By,
			&l.BillID, &l.BillSeqNo, &l.BillDeleted); err != nil {
			httpx.Fail(w, err)
			return
		}
		l.Label = label(l.Type, tname, no)
		out = append(out, l)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"rows": out, "total": total, "page": page, "page_size": pageSize})
}

// ======================= changes to a running order =======================

// lockOrder loads an open/billed order of this outlet FOR UPDATE inside tx.
func lockOrder(r *http.Request, tx pgx.Tx, id string) (tableID *string, status string, err error) {
	err = tx.QueryRow(r.Context(),
		`SELECT table_id::text, status FROM pos.orders WHERE id=$1::bigint AND outlet_id=$2::bigint FOR UPDATE`, id, outletOf(r)).Scan(&tableID, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", userErr(404, "order not found")
	}
	return
}

// freeTableIfIdle frees the table when no live order is left on it.
func freeTableIfIdle(r *http.Request, tx pgx.Tx, tableID *string) error {
	if tableID == nil {
		return nil
	}
	_, err := tx.Exec(r.Context(), `
		UPDATE catalog.dining_tables SET status='free' WHERE id=$1::bigint AND status <> 'blocked'
		  AND NOT EXISTS (SELECT 1 FROM pos.orders WHERE table_id=dining_tables.id AND status IN ('open','billed'))
		  AND NOT EXISTS (SELECT 1 FROM pos.orders o JOIN pos.kots k ON k.order_id=o.id WHERE o.table_id=dining_tables.id AND o.status='paid'
		                  AND o.source='qr' AND k.status IN ('new','preparing','ready'))`, *tableID) // a paid QR order is still being cooked
	return err
}

func reasonOf(w http.ResponseWriter, r *http.Request) (string, bool) {
	var in struct {
		Reason string `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return "", false
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if len(in.Reason) < 3 || len(in.Reason) > 200 {
		httpx.Error(w, http.StatusBadRequest, "write a short reason (3 to 200 characters)")
		return "", false
	}
	return in.Reason, true
}

// VoidItem removes one line from a running order. The reason and the person are recorded.
func (h *Handler) VoidItem(w http.ResponseWriter, r *http.Request) {
	oid, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	iid, ok := httpx.ID(w, r, "itemId")
	if !ok {
		return
	}
	reason, ok := reasonOf(w, r)
	if !ok {
		return
	}
	c := claims(r)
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
	tag, err := tx.Exec(r.Context(), `UPDATE pos.order_items SET status='void', void_reason=$3, voided_by=$4::bigint
		WHERE id=$1::bigint AND order_id=$2::bigint AND status='active'`, iid, oid, reason, c.Subject)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "item not found or already removed")
		return
	}
	var left int
	if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM pos.order_items WHERE order_id=$1::bigint AND status='active'`, oid).Scan(&left); err != nil {
		httpx.Fail(w, err)
		return
	}
	if left == 0 { // nothing left: close the order and free the table
		if err := cancelOrderTx(r, tx, oid, tableID, "all items removed"); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	audit(r.Context(), tx, c.BrandID, outletOf(r), c.Subject, "order.void_item", "order_item", iid, map[string]any{"order_id": oid, "reason": reason})
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	h.N.Event(outletOf(r), nil, "kot.updated", map[string]any{"order_id": oid})
	h.N.Event(outletOf(r), []string{"cashier", "waiter"}, "table.updated", map[string]any{"order_id": oid})
	ov, err := loadOrder(r.Context(), h.DB, outletOf(r), oid)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, ov)
}

func cancelOrderTx(r *http.Request, tx pgx.Tx, oid string, tableID *string, reason string) error {
	ctx := r.Context()
	if _, err := tx.Exec(ctx, `UPDATE pos.bills SET status='void' WHERE order_id=$1::bigint AND status='unpaid' AND deleted_at IS NULL`, oid); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE pos.kots SET status='cancelled' WHERE order_id=$1::bigint AND status IN ('pending_approval','new','preparing','ready')`, oid); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE pos.orders SET status='cancelled', closed_at=now(), cancelled_by=$3::bigint, cancel_reason=$4,
		notes=COALESCE(notes||E'\n','')||$2 WHERE id=$1::bigint`, oid, "cancelled: "+reason, claims(r).Subject, reason); err != nil {
		return err
	}
	return freeTableIfIdle(r, tx, tableID)
}

// Cancel closes a whole order that has not been paid.
func (h *Handler) Cancel(w http.ResponseWriter, r *http.Request) {
	oid, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	reason, ok := reasonOf(w, r)
	if !ok {
		return
	}
	c := claims(r)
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
		httpx.Error(w, http.StatusConflict, "only a running order can be cancelled")
		return
	}
	// what the slip must list, and which KOTs the kitchen has to stop (read before anything changes)
	items, err := cancelledItems(r.Context(), tx, "order_id::text=$1", oid)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	var kotNos []int
	var kitchenBusy bool
	krows, err := tx.Query(r.Context(), `SELECT kot_no, status IN ('new','preparing','ready') FROM pos.kots WHERE order_id=$1::bigint AND status <> 'cancelled' ORDER BY kot_no`, oid)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	for krows.Next() {
		var n int
		var busy bool
		if err := krows.Scan(&n, &busy); err != nil {
			krows.Close()
			httpx.Fail(w, err)
			return
		}
		kotNos = append(kotNos, n)
		kitchenBusy = kitchenBusy || busy
	}
	krows.Close()

	if err := cancelOrderTx(r, tx, oid, tableID, reason); err != nil {
		httpx.Fail(w, err)
		return
	}
	// the kots table keeps who/when/why for each KOT that was cancelled together with the order
	if _, err := tx.Exec(r.Context(), `UPDATE pos.kots SET cancelled_by=$2::bigint, cancelled_at=now(), cancel_reason=$3 WHERE order_id=$1::bigint AND status='cancelled' AND cancelled_at IS NULL`,
		oid, c.Subject, reason); err != nil {
		httpx.Fail(w, err)
		return
	}
	slip, err := buildSlip(r.Context(), tx, outletOf(r), oid, c.Subject, "order", reason, kotNos, items)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	audit(r.Context(), tx, c.BrandID, outletOf(r), c.Subject, "order.cancel", "order", oid, map[string]any{"reason": reason, "kots": kotNos})
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	if kitchenBusy { // nobody should cook a cancelled order
		h.N.Send(r.Context(), outletOf(r), []string{"kitchen"}, "kot.cancelled", "Order cancelled: "+slip.Label, reason, map[string]any{"order_id": oid})
	}
	h.N.Event(outletOf(r), nil, "kot.updated", map[string]any{"order_id": oid})
	h.N.Event(outletOf(r), []string{"cashier", "waiter"}, "table.updated", map[string]any{"order_id": oid})

	ov, err := loadOrder(r.Context(), h.DB, outletOf(r), oid)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	ov.CancelSlip = slip
	httpx.JSON(w, http.StatusOK, ov)
}

// Move shifts a running dine-in order to another EMPTY table.
func (h *Handler) Move(w http.ResponseWriter, r *http.Request) {
	oid, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		TableID string `json:"table_id"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if !httpx.IsID(in.TableID) {
		httpx.Error(w, http.StatusBadRequest, "choose a table")
		return
	}
	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	oldTable, status, err := lockOrder(r, tx, oid)
	if err != nil {
		h.fail(w, err)
		return
	}
	if oldTable == nil || (status != "open" && status != "billed") {
		httpx.Error(w, http.StatusConflict, "only a running dine-in order can be moved")
		return
	}
	var tstatus string
	err = tx.QueryRow(r.Context(), `SELECT status FROM catalog.dining_tables WHERE id=$1::bigint AND outlet_id=$2::bigint AND is_active FOR UPDATE`, in.TableID, outletOf(r)).Scan(&tstatus)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, http.StatusNotFound, "table not found")
		return
	} else if err != nil {
		httpx.Fail(w, err)
		return
	}
	var busy bool
	if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM pos.orders WHERE table_id=$1::bigint AND status IN ('open','billed'))`, in.TableID).Scan(&busy); err != nil {
		httpx.Fail(w, err)
		return
	}
	if tstatus != "free" || busy {
		httpx.Error(w, http.StatusConflict, "that table is not free. Use merge to combine tables")
		return
	}
	newStatus := "occupied"
	if status == "billed" {
		newStatus = "bill_requested"
	}
	if _, err := tx.Exec(r.Context(), `UPDATE pos.orders SET table_id=$2::bigint WHERE id=$1::bigint`, oid, in.TableID); err != nil {
		httpx.Fail(w, err)
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE catalog.dining_tables SET status=$2 WHERE id=$1::bigint`, in.TableID, newStatus); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := freeTableIfIdle(r, tx, oldTable); err != nil {
		httpx.Fail(w, err)
		return
	}
	// the QR session (if any) follows the guests to the new table
	_, _ = tx.Exec(r.Context(), `UPDATE qr.table_sessions SET table_id=$2::bigint WHERE table_id=$1::bigint AND status IN ('pending','active')`, *oldTable, in.TableID)
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	h.N.Event(outletOf(r), nil, "table.updated", map[string]any{"order_id": oid})
	h.N.Event(outletOf(r), nil, "kot.updated", map[string]any{"order_id": oid})
	ov, err := loadOrder(r.Context(), h.DB, outletOf(r), oid)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, ov)
}

// Merge adds all items of another running table to this order and frees the other table.
func (h *Handler) Merge(w http.ResponseWriter, r *http.Request) {
	oid, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		FromOrderID string `json:"from_order_id"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if !httpx.IsID(in.FromOrderID) || in.FromOrderID == oid {
		httpx.Error(w, http.StatusBadRequest, "choose another running table")
		return
	}
	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	// lock in a fixed order so two merges can never deadlock
	first, second := oid, in.FromOrderID
	if second < first {
		first, second = second, first
	}
	for _, id := range []string{first, second} {
		if _, _, err := lockOrder(r, tx, id); err != nil {
			h.fail(w, err)
			return
		}
	}
	toTable, toStatus, _ := lockOrder(r, tx, oid)
	fromTable, fromStatus, _ := lockOrder(r, tx, in.FromOrderID)
	if toTable == nil || fromTable == nil || (toStatus != "open" && toStatus != "billed") || (fromStatus != "open" && fromStatus != "billed") {
		httpx.Error(w, http.StatusConflict, "both must be running dine-in orders")
		return
	}
	var paidBills int
	if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM pos.bills WHERE order_id::text = ANY($1) AND status='paid'`, []string{oid, in.FromOrderID}).Scan(&paidBills); err != nil || paidBills > 0 {
		httpx.Error(w, http.StatusConflict, "a paid order cannot be merged")
		return
	}
	// each statement gets exactly the parameters it uses (Postgres rejects unused ones)
	for _, st := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE pos.order_items SET order_id=$1::bigint WHERE order_id=$2::bigint`, []any{oid, in.FromOrderID}},
		{`UPDATE pos.kots SET order_id=$1::bigint WHERE order_id=$2::bigint`, []any{oid, in.FromOrderID}},
		{`UPDATE pos.bills SET status='void' WHERE order_id=$1::bigint AND status='unpaid' AND deleted_at IS NULL`, []any{in.FromOrderID}},
		{`UPDATE pos.orders SET status='cancelled', closed_at=now(), notes=COALESCE(notes||E'\n','')||'merged into another table' WHERE id=$1::bigint`, []any{in.FromOrderID}},
		{`UPDATE pos.orders SET status='open', bill_requested_at=NULL WHERE id=$1::bigint`, []any{oid}},
	} {
		if _, err := tx.Exec(r.Context(), st.sql, st.args...); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	if err := freeTableIfIdle(r, tx, fromTable); err != nil {
		httpx.Fail(w, err)
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE catalog.dining_tables SET status='occupied' WHERE id=$1::bigint`, *toTable); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	h.N.Event(outletOf(r), nil, "table.updated", map[string]any{"order_id": oid})
	h.N.Event(outletOf(r), nil, "kot.updated", map[string]any{"order_id": oid})
	ov, err := loadOrder(r.Context(), h.DB, outletOf(r), oid)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, ov)
}

// RequestBill is the waiter saying "the guests want the bill": the cashier is told.
func (h *Handler) RequestBill(w http.ResponseWriter, r *http.Request) {
	oid, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var lbl string
	var total int64
	err := h.DB.QueryRow(r.Context(), `
		UPDATE pos.orders o SET bill_requested_at=COALESCE(bill_requested_at, now())
		WHERE o.id=$1::bigint AND o.outlet_id=$2::bigint AND o.status IN ('open','billed')
		RETURNING o.order_type,  COALESCE((SELECT sum(quantity*unit_price) FROM pos.order_items i WHERE i.order_id=o.id AND i.status='active'),0)`,
		oid, outletOf(r)).Scan(&lbl, &total)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, http.StatusNotFound, "order not found or already closed")
		return
	} else if err != nil {
		httpx.Fail(w, err)
		return
	}
	h.markBillRequested(r, outletOf(r), oid)
	w.WriteHeader(http.StatusNoContent)
}

// markBillRequested sets the table status and tells the cashier (used by staff and by QR guests).
func (h *Handler) markBillRequested(r *http.Request, outlet, orderID string) {
	var tableID *string
	var lbl string
	var no int
	var tname, otype string
	_ = h.DB.QueryRow(r.Context(), `
		SELECT o.table_id::text, o.order_type, o.order_no, COALESCE(t.name,'') FROM pos.orders o LEFT JOIN catalog.dining_tables t ON t.id=o.table_id WHERE o.id=$1::bigint`,
		orderID).Scan(&tableID, &otype, &no, &tname)
	lbl = label(otype, tname, no)
	if tableID != nil {
		_, _ = h.DB.Exec(r.Context(), `UPDATE catalog.dining_tables SET status='bill_requested' WHERE id=$1::bigint AND status='occupied'`, *tableID)
	}
	h.N.Send(r.Context(), outlet, []string{"cashier"}, "bill.requested", "Bill requested: "+lbl, "Please prepare the bill", map[string]any{"order_id": orderID})
	h.N.Event(outlet, []string{"cashier", "waiter"}, "table.updated", map[string]any{"order_id": orderID})
}

// RequestBillFor lets the QR module raise the same request.
func (h *Handler) RequestBillFor(r *http.Request, outlet, orderID string) error {
	tag, err := h.DB.Exec(r.Context(), `UPDATE pos.orders SET bill_requested_at=COALESCE(bill_requested_at, now()) WHERE id=$1::bigint AND outlet_id=$2::bigint AND status IN ('open','billed')`, orderID, outlet)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return userErr(404, "nothing to bill yet")
	}
	h.markBillRequested(r, outlet, orderID)
	return nil
}
