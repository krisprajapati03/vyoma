// Package inventory holds raw materials, suppliers, purchases, the stock ledger and recipes.
// Stock is kept per outlet. Cost is a weighted average in paise per base unit.
package inventory

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Handler struct{ DB *pgxpool.Pool }

func New(db *pgxpool.Pool) *Handler { return &Handler{DB: db} }

var units = []string{"kg", "g", "l", "ml", "pcs"}

// units in the same family can be used as display unit for each other (display only, no conversion of stored data)
var unitFamily = map[string]string{"kg": "w", "g": "w", "l": "v", "ml": "v", "pcs": "c"}

func validUnit(u string) bool { _, ok := unitFamily[u]; return ok }

func (h *Handler) Units(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, units)
}

type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func audit(ctx context.Context, e execer, r *http.Request, action, entity, entityID string, meta map[string]any) {
	c := auth.FromContext(r.Context())
	b, _ := json.Marshal(meta)
	_, _ = e.Exec(ctx, `INSERT INTO core.audit_logs (brand_id, outlet_id, user_id, action, entity, entity_id, meta)
		VALUES ($1::bigint,$2::bigint,$3::bigint,$4,$5,$6,$7::jsonb)`,
		c.BrandID, auth.OutletID(r.Context()), c.Subject, action, entity, entityID, string(b))
}

func r3(f float64) float64 { return math.Round(f*1000) / 1000 }

func okNum(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) && math.Abs(f) <= 1e9 }

func clean(s string, max int) (string, bool) {
	s = strings.TrimSpace(s)
	return s, len(s) <= max
}

func validDate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// move changes the stock of one material and writes the ledger row. qty is signed.
// It returns the new balance. The material must belong to the outlet.
func move(ctx context.Context, tx pgx.Tx, outlet, material, typ string, qty float64, refType, refID, reason, userID string) (float64, error) {
	var bal float64
	err := tx.QueryRow(ctx, `UPDATE inventory.materials SET current_stock = current_stock + $3::numeric
		WHERE id=$1::bigint AND outlet_id=$2::bigint RETURNING current_stock::float8`, material, outlet, qty).Scan(&bal)
	if err != nil {
		return 0, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO inventory.movements (outlet_id, material_id, type, quantity, balance_after, ref_type, ref_id, reason, created_by)
		VALUES ($1::bigint,$2::bigint,$3,$4::numeric,$5::numeric,NULLIF($6,''),NULLIF($7,'')::bigint,NULLIF($8,''),NULLIF($9,'')::bigint)`,
		outlet, material, typ, qty, bal, refType, refID, reason, userID)
	return bal, err
}

// ======================= materials =======================

type material struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Unit         string  `json:"unit"`
	DisplayUnit  string  `json:"display_unit"`
	CurrentStock float64 `json:"current_stock"`
	MinStock     float64 `json:"min_stock"`
	CostPerUnit  int64   `json:"cost_per_unit"`
	IsActive     bool    `json:"is_active"`
	Low          bool    `json:"low"`
	Negative     bool    `json:"negative"`
	Value        int64   `json:"value"` // paise
}

const materialCols = `m.id::text, m.name, m.unit, COALESCE(m.display_unit,''), m.current_stock::float8, m.min_stock::float8,
	m.cost_per_unit, m.is_active, (m.current_stock <= m.min_stock), (m.current_stock < 0),
	round(GREATEST(m.current_stock,0) * m.cost_per_unit)::bigint`

func (h *Handler) listMaterials(w http.ResponseWriter, r *http.Request, lowOnly bool) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	low := lowOnly || r.URL.Query().Get("low") == "1"
	rows, err := h.DB.Query(r.Context(), `SELECT `+materialCols+` FROM inventory.materials m
		WHERE m.outlet_id=$1::bigint AND m.is_active
		  AND ($2='' OR m.name ILIKE '%'||$2||'%') AND (NOT $3 OR m.current_stock <= m.min_stock)
		ORDER BY m.name`, auth.OutletID(r.Context()), q, low)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []material{}
	for rows.Next() {
		var m material
		if err := rows.Scan(&m.ID, &m.Name, &m.Unit, &m.DisplayUnit, &m.CurrentStock, &m.MinStock, &m.CostPerUnit, &m.IsActive, &m.Low, &m.Negative, &m.Value); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, m)
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) ListMaterials(w http.ResponseWriter, r *http.Request) { h.listMaterials(w, r, false) }
func (h *Handler) LowStock(w http.ResponseWriter, r *http.Request)      { h.listMaterials(w, r, true) }

type materialIn struct {
	Name         string   `json:"name"`
	Unit         string   `json:"unit"`
	DisplayUnit  string   `json:"display_unit"`
	MinStock     float64  `json:"min_stock"`
	CostPerUnit  int64    `json:"cost_per_unit"`
	OpeningStock *float64 `json:"opening_stock"` // create only
}

func (in *materialIn) valid(w http.ResponseWriter, create bool) bool {
	var ok bool
	if in.Name, ok = clean(in.Name, 80); !ok || in.Name == "" {
		httpx.Error(w, http.StatusBadRequest, "material name is required (max 80 characters)")
		return false
	}
	if !validUnit(in.Unit) {
		httpx.Error(w, http.StatusBadRequest, "unit must be one of kg, g, l, ml, pcs")
		return false
	}
	if in.DisplayUnit != "" && (!validUnit(in.DisplayUnit) || unitFamily[in.DisplayUnit] != unitFamily[in.Unit]) {
		httpx.Error(w, http.StatusBadRequest, "display unit must match the unit (kg/g, l/ml)")
		return false
	}
	if !okNum(in.MinStock) || in.MinStock < 0 {
		httpx.Error(w, http.StatusBadRequest, "minimum stock cannot be negative")
		return false
	}
	if in.CostPerUnit < 0 || in.CostPerUnit > 100000000000 {
		httpx.Error(w, http.StatusBadRequest, "cost must be zero or more")
		return false
	}
	if create && in.OpeningStock != nil && (!okNum(*in.OpeningStock) || *in.OpeningStock < 0) {
		httpx.Error(w, http.StatusBadRequest, "opening stock cannot be negative")
		return false
	}
	in.MinStock = r3(in.MinStock)
	return true
}

func (h *Handler) CreateMaterial(w http.ResponseWriter, r *http.Request) {
	var in materialIn
	if !httpx.Decode(w, r, &in) || !in.valid(w, true) {
		return
	}
	outlet := auth.OutletID(r.Context())
	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	var id string
	err = tx.QueryRow(r.Context(), `INSERT INTO inventory.materials (outlet_id, name, unit, display_unit, min_stock, cost_per_unit)
		VALUES ($1::bigint,$2,$3,NULLIF($4,''),$5::numeric,$6) RETURNING id::text`,
		outlet, in.Name, in.Unit, in.DisplayUnit, in.MinStock, in.CostPerUnit).Scan(&id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if in.OpeningStock != nil && r3(*in.OpeningStock) > 0 {
		if _, err = move(r.Context(), tx, outlet, id, "opening", r3(*in.OpeningStock), "", "", "Opening stock", auth.FromContext(r.Context()).Subject); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	audit(r.Context(), tx, r, "inventory.material.create", "inv_material", id, map[string]any{"name": in.Name})
	if err = tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (h *Handler) UpdateMaterial(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in materialIn
	if !httpx.Decode(w, r, &in) || !in.valid(w, false) {
		return
	}
	tag, err := h.DB.Exec(r.Context(), `UPDATE inventory.materials SET name=$3, unit=$4, display_unit=NULLIF($5,''), min_stock=$6::numeric, cost_per_unit=$7
		WHERE id=$1::bigint AND outlet_id=$2::bigint AND is_active`,
		id, auth.OutletID(r.Context()), in.Name, in.Unit, in.DisplayUnit, in.MinStock, in.CostPerUnit)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	audit(r.Context(), h.DB, r, "inventory.material.update", "inv_material", id, map[string]any{"name": in.Name})
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) DeleteMaterial(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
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
	tag, err := tx.Exec(r.Context(), `UPDATE inventory.materials SET is_active=false WHERE id=$1::bigint AND outlet_id=$2::bigint AND is_active`, id, outlet)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	// a removed material must not keep deducting stock through recipes
	if _, err = tx.Exec(r.Context(), `DELETE FROM inventory.recipe_lines WHERE material_id=$1::bigint`, id); err != nil {
		httpx.Fail(w, err)
		return
	}
	audit(r.Context(), tx, r, "inventory.material.delete", "inv_material", id, nil)
	if err = tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Wastage removes stock with a mandatory reason.
func (h *Handler) Wastage(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Quantity float64 `json:"quantity"`
		Reason   string  `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	reason, okr := clean(in.Reason, 200)
	if !okNum(in.Quantity) || r3(in.Quantity) <= 0 {
		httpx.Error(w, http.StatusBadRequest, "wastage quantity must be more than zero")
		return
	}
	if !okr || reason == "" {
		httpx.Error(w, http.StatusBadRequest, "please give a reason for the wastage (max 200 characters)")
		return
	}
	h.applyMove(w, r, id, "wastage", func(float64) float64 { return -r3(in.Quantity) }, reason)
}

// Adjust sets the stock to the counted value and records the difference.
func (h *Handler) Adjust(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Counted *float64 `json:"counted"`
		Reason  string   `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	reason, okr := clean(in.Reason, 200)
	if in.Counted == nil || !okNum(*in.Counted) || *in.Counted < 0 {
		httpx.Error(w, http.StatusBadRequest, "counted stock is required and cannot be negative")
		return
	}
	if !okr {
		httpx.Error(w, http.StatusBadRequest, "reason is too long (max 200 characters)")
		return
	}
	if reason == "" {
		reason = "Stock count correction"
	}
	counted := r3(*in.Counted)
	h.applyMove(w, r, id, "adjustment", func(cur float64) float64 { return r3(counted - cur) }, reason)
}

func (h *Handler) applyMove(w http.ResponseWriter, r *http.Request, id, typ string, delta func(cur float64) float64, reason string) {
	outlet := auth.OutletID(r.Context())
	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	var cur float64
	if err = tx.QueryRow(r.Context(), `SELECT current_stock::float8 FROM inventory.materials WHERE id=$1::bigint AND outlet_id=$2::bigint AND is_active FOR UPDATE`, id, outlet).Scan(&cur); err != nil {
		httpx.Fail(w, err)
		return
	}
	d := delta(cur)
	if d == 0 {
		httpx.JSON(w, http.StatusOK, map[string]any{"difference": 0, "current_stock": cur})
		return
	}
	bal, err := move(r.Context(), tx, outlet, id, typ, d, "", "", reason, auth.FromContext(r.Context()).Subject)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	audit(r.Context(), tx, r, "inventory."+typ, "inv_material", id, map[string]any{"quantity": d, "reason": reason})
	if err = tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"difference": d, "current_stock": bal})
}

// Valuation: sum(stock*cost) of positive stock.
func (h *Handler) Valuation(w http.ResponseWriter, r *http.Request) {
	var total int64
	var n, low, neg int
	err := h.DB.QueryRow(r.Context(), `SELECT COALESCE(sum(round(GREATEST(current_stock,0)*cost_per_unit)),0)::bigint, count(*),
		count(*) FILTER (WHERE current_stock <= min_stock), count(*) FILTER (WHERE current_stock < 0)
		FROM inventory.materials WHERE outlet_id=$1::bigint AND is_active`, auth.OutletID(r.Context())).Scan(&total, &n, &low, &neg)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"total_value": total, "materials": n, "low_stock": low, "negative_stock": neg})
}

// ======================= movements =======================

type movement struct {
	ID           string  `json:"id"`
	MaterialID   string  `json:"material_id"`
	MaterialName string  `json:"material_name"`
	Unit         string  `json:"unit"`
	Type         string  `json:"type"`
	Quantity     float64 `json:"quantity"`
	BalanceAfter float64 `json:"balance_after"`
	RefType      string  `json:"ref_type"`
	RefID        string  `json:"ref_id"`
	Reason       string  `json:"reason"`
	CreatedBy    string  `json:"created_by"`
	CreatedAt    string  `json:"created_at"`
}

func (h *Handler) Movements(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	mat, typ, from, to := q.Get("material_id"), q.Get("type"), q.Get("from"), q.Get("to")
	if mat != "" && !httpx.IsID(mat) {
		httpx.Error(w, http.StatusBadRequest, "invalid material")
		return
	}
	switch typ {
	case "", "purchase", "sale", "wastage", "adjustment", "opening":
	default:
		httpx.Error(w, http.StatusBadRequest, "invalid type")
		return
	}
	for _, d := range []string{from, to} {
		if d != "" && !validDate(d) {
			httpx.Error(w, http.StatusBadRequest, "dates must look like 2026-01-31")
			return
		}
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	if offset < 0 {
		offset = 0
	}
	rows, err := h.DB.Query(r.Context(), `SELECT v.id::text, v.material_id::text, m.name, m.unit, v.type, v.quantity::float8, v.balance_after::float8,
		COALESCE(v.ref_type,''), COALESCE(v.ref_id::text,''), COALESCE(v.reason,''), COALESCE(u.name,''), v.created_at::text
		FROM inventory.movements v JOIN inventory.materials m ON m.id=v.material_id LEFT JOIN core.users u ON u.id=v.created_by
		WHERE v.outlet_id=$1::bigint AND ($2='' OR v.material_id::text=$2) AND ($3='' OR v.type=$3)
		  AND ($4='' OR (v.created_at AT TIME ZONE 'Asia/Kolkata')::date >= $4::date)
		  AND ($5='' OR (v.created_at AT TIME ZONE 'Asia/Kolkata')::date <= $5::date)
		ORDER BY v.created_at DESC, v.id LIMIT $6 OFFSET $7`, auth.OutletID(r.Context()), mat, typ, from, to, limit, offset)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []movement{}
	for rows.Next() {
		var m movement
		if err := rows.Scan(&m.ID, &m.MaterialID, &m.MaterialName, &m.Unit, &m.Type, &m.Quantity, &m.BalanceAfter, &m.RefType, &m.RefID, &m.Reason, &m.CreatedBy, &m.CreatedAt); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, m)
	}
	httpx.JSON(w, http.StatusOK, out)
}
