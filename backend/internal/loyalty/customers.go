package loyalty

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5"
)

// ======================= settings (brand) =======================

func (h *Handler) GetSettings(w http.ResponseWriter, r *http.Request) {
	s, err := LoadSettings(r.Context(), h.DB, brandOf(r))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, s)
}

func (h *Handler) PutSettings(w http.ResponseWriter, r *http.Request) {
	var in Settings
	if !httpx.Decode(w, r, &in) {
		return
	}
	switch {
	case in.EarnPer100 < 0 || in.EarnPer100 > 1000:
		httpx.Error(w, http.StatusBadRequest, "points per 100 rupees must be between 0 and 1000")
		return
	case in.PointValue < 1 || in.PointValue > 100000:
		httpx.Error(w, http.StatusBadRequest, "one point must be worth between 1 paisa and 1000 rupees")
		return
	case in.MinRedeem < 0 || in.MinRedeem > 1_000_000:
		httpx.Error(w, http.StatusBadRequest, "invalid minimum points")
		return
	case in.MaxRedeemBP < 0 || in.MaxRedeemBP > 10000:
		httpx.Error(w, http.StatusBadRequest, "the share of a bill points can pay must be between 0% and 100%")
		return
	}
	c := auth.FromContext(r.Context())
	if _, err := h.DB.Exec(r.Context(), `
		UPDATE core.brands SET loyalty_enabled=$2, loyalty_earn_per_100=$3, loyalty_point_value=$4, loyalty_min_redeem=$5, loyalty_max_redeem_bp=$6
		WHERE id=$1::bigint`, c.BrandID, in.Enabled, in.EarnPer100, in.PointValue, in.MinRedeem, in.MaxRedeemBP); err != nil {
		httpx.Fail(w, err)
		return
	}
	_, _ = h.DB.Exec(r.Context(), `INSERT INTO core.audit_logs (brand_id, outlet_id, user_id, action, entity, entity_id, meta)
		VALUES ($1::bigint, NULLIF($2,'')::bigint, $3::bigint, 'loyalty.settings', 'brand', $1, $4)`,
		c.BrandID, auth.OutletID(r.Context()), c.Subject, in)
	w.WriteHeader(http.StatusNoContent)
}

// ======================= customers =======================

type Customer struct {
	ID          string     `json:"id"`
	Phone       string     `json:"phone"`
	Name        string     `json:"name"`
	Points      int64      `json:"points"`
	Visits      int        `json:"visits"`
	TotalSpent  int64      `json:"total_spent"`
	LastVisitAt *time.Time `json:"last_visit_at"`
}

const customerCols = `id::text, phone, COALESCE(name,''), points, visits, total_spent, last_visit_at`

func scanCustomer(row pgx.Row) (Customer, error) {
	var c Customer
	err := row.Scan(&c.ID, &c.Phone, &c.Name, &c.Points, &c.Visits, &c.TotalSpent, &c.LastVisitAt)
	return c, err
}

// Lookup finds a customer by mobile number (the cashier types the number at the counter).
func (h *Handler) Lookup(w http.ResponseWriter, r *http.Request) {
	phone, ok := NormalizePhone(r.URL.Query().Get("phone"))
	if !ok {
		httpx.Error(w, http.StatusBadRequest, "enter a 10 digit mobile number")
		return
	}
	s, err := LoadSettings(r.Context(), h.DB, brandOf(r))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	c, err := scanCustomer(h.DB.QueryRow(r.Context(), `SELECT `+customerCols+` FROM loyalty.customers WHERE brand_id=$1::bigint AND phone=$2`, brandOf(r), phone))
	if err == pgx.ErrNoRows {
		httpx.JSON(w, http.StatusOK, map[string]any{"found": false, "phone": phone, "settings": s})
		return
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"found": true, "phone": phone, "customer": c, "settings": s})
}

// List is the customer book of the Admin app: latest visit first, with an optional search by name or number.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) > 40 {
		httpx.Error(w, http.StatusBadRequest, "search is too long")
		return
	}
	limit := 100
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= 500 {
		limit = v
	}
	rows, err := h.DB.Query(r.Context(), `
		SELECT `+customerCols+` FROM loyalty.customers
		WHERE brand_id=$1::bigint AND ($2='' OR phone LIKE '%'||$2||'%' OR name ILIKE '%'||$2||'%')
		ORDER BY last_visit_at DESC NULLS LAST, created_at DESC LIMIT $3`, brandOf(r), q, limit)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []Customer{}
	for rows.Next() {
		c, err := scanCustomer(rows)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, c)
	}
	rows.Close()
	var total, pointsOut int64
	_ = h.DB.QueryRow(r.Context(), `SELECT count(*), COALESCE(sum(points),0) FROM loyalty.customers WHERE brand_id=$1::bigint`, brandOf(r)).Scan(&total, &pointsOut)
	httpx.JSON(w, http.StatusOK, map[string]any{"customers": out, "total": total, "points_outstanding": pointsOut})
}

type ledgerRow struct {
	Kind         string    `json:"kind"`
	Points       int64     `json:"points"`
	BalanceAfter int64     `json:"balance_after"`
	Note         string    `json:"note"`
	InvoiceNo    string    `json:"invoice_no"`
	At           time.Time `json:"at"`
}

func (h *Handler) Ledger(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	c, err := scanCustomer(h.DB.QueryRow(r.Context(), `SELECT `+customerCols+` FROM loyalty.customers WHERE id=$1::bigint AND brand_id=$2::bigint`, id, brandOf(r)))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	rows, err := h.DB.Query(r.Context(), `
		SELECT l.kind, l.points, l.balance_after, COALESCE(l.note,''), COALESCE(b.invoice_no,''), l.created_at
		FROM loyalty.ledger l LEFT JOIN pos.bills b ON b.id=l.bill_id WHERE l.customer_id=$1::bigint ORDER BY l.created_at DESC LIMIT 200`, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []ledgerRow{}
	for rows.Next() {
		var l ledgerRow
		if err := rows.Scan(&l.Kind, &l.Points, &l.BalanceAfter, &l.Note, &l.InvoiceNo, &l.At); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, l)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"customer": c, "ledger": out})
}

// Adjust is a manual correction by the owner or a manager (always with a note). It is a ledger line like any other.
func (h *Handler) Adjust(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	c := auth.FromContext(r.Context())
	if c.Role != "owner" && c.Role != "manager" {
		httpx.Error(w, http.StatusForbidden, "only the owner or a manager can correct points")
		return
	}
	var in struct {
		Points int64  `json:"points"`
		Note   string `json:"note"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	switch {
	case in.Points == 0 || in.Points < -1_000_000 || in.Points > 1_000_000:
		httpx.Error(w, http.StatusBadRequest, "enter the points to add or remove")
		return
	case in.Note == "" || len(in.Note) > 120:
		httpx.Error(w, http.StatusBadRequest, "write a short reason (max 120 characters)")
		return
	}
	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	var left int64
	err = tx.QueryRow(r.Context(), `UPDATE loyalty.customers SET points = points + $3 WHERE id=$1::bigint AND brand_id=$2::bigint AND points + $3 >= 0 RETURNING points`,
		id, c.BrandID, in.Points).Scan(&left)
	if err == pgx.ErrNoRows {
		httpx.Error(w, http.StatusConflict, "the customer does not have that many points")
		return
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if _, err := tx.Exec(r.Context(), `INSERT INTO loyalty.ledger (customer_id, kind, points, balance_after, note, created_by)
		VALUES ($1::bigint,'adjust',$2,$3,$4,$5::bigint)`, id, in.Points, left, in.Note, c.Subject); err != nil {
		httpx.Fail(w, err)
		return
	}
	_, _ = tx.Exec(r.Context(), `INSERT INTO core.audit_logs (brand_id, outlet_id, user_id, action, entity, entity_id, meta)
		VALUES ($1::bigint, NULLIF($2,'')::bigint, $3::bigint, 'loyalty.adjust', 'customer', $4, $5)`,
		c.BrandID, auth.OutletID(r.Context()), c.Subject, id, map[string]any{"points": in.Points, "note": in.Note})
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ======================= attach a customer to an order =======================

// Attach puts a customer (found or created by mobile number) on an open order. The bill then earns / redeems points.
func (h *Handler) Attach(w http.ResponseWriter, r *http.Request) {
	oid, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Phone string `json:"phone"`
		Name  string `json:"name"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	phone, ok := NormalizePhone(in.Phone)
	if !ok {
		httpx.Error(w, http.StatusBadRequest, "enter a 10 digit mobile number")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if len(in.Name) > 60 {
		httpx.Error(w, http.StatusBadRequest, "name is too long")
		return
	}
	c := auth.FromContext(r.Context())
	outlet := auth.OutletID(r.Context())

	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	var status string
	if err := tx.QueryRow(r.Context(), `SELECT status FROM pos.orders WHERE id=$1::bigint AND outlet_id=$2::bigint FOR UPDATE`, oid, outlet).Scan(&status); err != nil {
		httpx.Fail(w, err)
		return
	}
	if status != "open" && status != "billed" {
		httpx.Error(w, http.StatusConflict, "this order is already closed")
		return
	}
	var cid string
	err = tx.QueryRow(r.Context(), `
		INSERT INTO loyalty.customers (brand_id, phone, name) VALUES ($1::bigint, $2, NULLIF($3,''))
		ON CONFLICT (brand_id, phone) DO UPDATE SET name = COALESCE(NULLIF($3,''), customers.name)
		RETURNING id::text`, c.BrandID, phone, in.Name).Scan(&cid)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE pos.orders SET customer_id=$2::bigint, customer_phone=$3,
		customer_name=COALESCE((SELECT name FROM loyalty.customers WHERE id=$2::bigint), customer_name) WHERE id=$1::bigint`, oid, cid, phone); err != nil {
		httpx.Fail(w, err)
		return
	}
	cust, err := scanCustomer(tx.QueryRow(r.Context(), `SELECT `+customerCols+` FROM loyalty.customers WHERE id=$1::bigint`, cid))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"customer": cust})
}

// Detach removes the customer from an order that is not paid yet. Points were only ever deducted at payment,
// so nothing has to be given back; the unpaid bill simply loses its redeemed points and is re-made when opened.
func (h *Handler) Detach(w http.ResponseWriter, r *http.Request) {
	oid, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	outlet := auth.OutletID(r.Context())
	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	var status string
	if err := tx.QueryRow(r.Context(), `SELECT status FROM pos.orders WHERE id=$1::bigint AND outlet_id=$2::bigint FOR UPDATE`, oid, outlet).Scan(&status); err != nil {
		httpx.Fail(w, err)
		return
	}
	if status != "open" && status != "billed" {
		httpx.Error(w, http.StatusConflict, "this order is already closed")
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE pos.orders SET customer_id=NULL WHERE id=$1::bigint`, oid); err != nil {
		httpx.Fail(w, err)
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE pos.bills SET loyalty_points=0, loyalty_amount=0 WHERE order_id=$1::bigint AND status='unpaid' AND deleted_at IS NULL AND loyalty_points > 0`, oid); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
