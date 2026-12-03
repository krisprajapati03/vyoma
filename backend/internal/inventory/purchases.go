package inventory

import (
	"errors"
	"net/http"
	"strings"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5"
)

// ======================= suppliers =======================

type supplier struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Phone   string `json:"phone"`
	GSTIN   string `json:"gstin"`
	Address string `json:"address"`
	Notes   string `json:"notes"`
}

func (h *Handler) ListSuppliers(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	rows, err := h.DB.Query(r.Context(), `SELECT id::text, name, COALESCE(phone,''), COALESCE(gstin,''), COALESCE(address,''), COALESCE(notes,'')
		FROM inventory.suppliers WHERE outlet_id=$1::bigint AND is_active AND ($2='' OR name ILIKE '%'||$2||'%') ORDER BY name`,
		auth.OutletID(r.Context()), q)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []supplier{}
	for rows.Next() {
		var s supplier
		if err := rows.Scan(&s.ID, &s.Name, &s.Phone, &s.GSTIN, &s.Address, &s.Notes); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, s)
	}
	httpx.JSON(w, http.StatusOK, out)
}

type supplierIn struct {
	Name    string `json:"name"`
	Phone   string `json:"phone"`
	GSTIN   string `json:"gstin"`
	Address string `json:"address"`
	Notes   string `json:"notes"`
}

func (in *supplierIn) valid(w http.ResponseWriter) bool {
	var ok1, ok2, ok3, ok4, ok5 bool
	in.Name, ok1 = clean(in.Name, 80)
	in.Phone, ok2 = clean(in.Phone, 20)
	in.GSTIN, ok3 = clean(strings.ToUpper(in.GSTIN), 15)
	in.Address, ok4 = clean(in.Address, 300)
	in.Notes, ok5 = clean(in.Notes, 500)
	switch {
	case in.Name == "" || !ok1:
		httpx.Error(w, http.StatusBadRequest, "supplier name is required (max 80 characters)")
	case !ok2:
		httpx.Error(w, http.StatusBadRequest, "phone number is too long")
	case !ok3 || (in.GSTIN != "" && len(in.GSTIN) != 15):
		httpx.Error(w, http.StatusBadRequest, "GSTIN must be 15 characters")
	case !ok4 || !ok5:
		httpx.Error(w, http.StatusBadRequest, "address or notes are too long")
	default:
		return true
	}
	return false
}

func (h *Handler) CreateSupplier(w http.ResponseWriter, r *http.Request) {
	var in supplierIn
	if !httpx.Decode(w, r, &in) || !in.valid(w) {
		return
	}
	var id string
	err := h.DB.QueryRow(r.Context(), `INSERT INTO inventory.suppliers (outlet_id, name, phone, gstin, address, notes)
		VALUES ($1::bigint,$2,NULLIF($3,''),NULLIF($4,''),NULLIF($5,''),NULLIF($6,'')) RETURNING id::text`,
		auth.OutletID(r.Context()), in.Name, in.Phone, in.GSTIN, in.Address, in.Notes).Scan(&id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	audit(r.Context(), h.DB, r, "inventory.supplier.create", "inv_supplier", id, map[string]any{"name": in.Name})
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (h *Handler) UpdateSupplier(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in supplierIn
	if !httpx.Decode(w, r, &in) || !in.valid(w) {
		return
	}
	tag, err := h.DB.Exec(r.Context(), `UPDATE inventory.suppliers SET name=$3, phone=NULLIF($4,''), gstin=NULLIF($5,''), address=NULLIF($6,''), notes=NULLIF($7,'')
		WHERE id=$1::bigint AND outlet_id=$2::bigint AND is_active`, id, auth.OutletID(r.Context()), in.Name, in.Phone, in.GSTIN, in.Address, in.Notes)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	audit(r.Context(), h.DB, r, "inventory.supplier.update", "inv_supplier", id, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) DeleteSupplier(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	tag, err := h.DB.Exec(r.Context(), `UPDATE inventory.suppliers SET is_active=false WHERE id=$1::bigint AND outlet_id=$2::bigint AND is_active`, id, auth.OutletID(r.Context()))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	audit(r.Context(), h.DB, r, "inventory.supplier.delete", "inv_supplier", id, nil)
	w.WriteHeader(http.StatusNoContent)
}

// ======================= purchases =======================

type purchaseLine struct {
	MaterialID   string  `json:"material_id"`
	MaterialName string  `json:"material_name,omitempty"`
	Unit         string  `json:"unit,omitempty"`
	Quantity     float64 `json:"quantity"`
	UnitCost     int64   `json:"unit_cost"` // paise per base unit
	LineTotal    int64   `json:"line_total,omitempty"`
}

type purchase struct {
	ID            string         `json:"id"`
	SupplierID    string         `json:"supplier_id"`
	SupplierName  string         `json:"supplier_name"`
	InvoiceNo     string         `json:"invoice_no"`
	PurchaseDate  string         `json:"purchase_date"`
	Note          string         `json:"note"`
	PaymentStatus string         `json:"payment_status"`
	Total         int64          `json:"total"`
	Status        string         `json:"status"`
	LineCount     int            `json:"line_count"`
	CreatedBy     string         `json:"created_by"`
	Lines         []purchaseLine `json:"lines,omitempty"`
}

const purchaseCols = `p.id::text, COALESCE(p.supplier_id::text,''), COALESCE(s.name,''), COALESCE(p.invoice_no,''), p.purchase_date::text,
	COALESCE(p.note,''), p.payment_status, p.total, p.status, (SELECT count(*) FROM inventory.purchase_lines l WHERE l.purchase_id=p.id), COALESCE(u.name,'')`

func (h *Handler) ListPurchases(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, to, sup := q.Get("from"), q.Get("to"), q.Get("supplier_id")
	for _, d := range []string{from, to} {
		if d != "" && !validDate(d) {
			httpx.Error(w, http.StatusBadRequest, "dates must look like 2026-01-31")
			return
		}
	}
	if sup != "" && !httpx.IsID(sup) {
		httpx.Error(w, http.StatusBadRequest, "invalid supplier")
		return
	}
	rows, err := h.DB.Query(r.Context(), `SELECT `+purchaseCols+` FROM inventory.purchases p
		LEFT JOIN inventory.suppliers s ON s.id=p.supplier_id LEFT JOIN core.users u ON u.id=p.created_by
		WHERE p.outlet_id=$1::bigint AND ($2='' OR p.purchase_date >= $2::date) AND ($3='' OR p.purchase_date <= $3::date)
		  AND ($4='' OR p.supplier_id::text=$4)
		ORDER BY p.purchase_date DESC, p.created_at DESC LIMIT 200`, auth.OutletID(r.Context()), from, to, sup)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []purchase{}
	for rows.Next() {
		var p purchase
		if err := rows.Scan(&p.ID, &p.SupplierID, &p.SupplierName, &p.InvoiceNo, &p.PurchaseDate, &p.Note, &p.PaymentStatus, &p.Total, &p.Status, &p.LineCount, &p.CreatedBy); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, p)
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) GetPurchase(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var p purchase
	err := h.DB.QueryRow(r.Context(), `SELECT `+purchaseCols+` FROM inventory.purchases p
		LEFT JOIN inventory.suppliers s ON s.id=p.supplier_id LEFT JOIN core.users u ON u.id=p.created_by
		WHERE p.id=$1::bigint AND p.outlet_id=$2::bigint`, id, auth.OutletID(r.Context())).
		Scan(&p.ID, &p.SupplierID, &p.SupplierName, &p.InvoiceNo, &p.PurchaseDate, &p.Note, &p.PaymentStatus, &p.Total, &p.Status, &p.LineCount, &p.CreatedBy)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	rows, err := h.DB.Query(r.Context(), `SELECT l.material_id::text, m.name, m.unit, l.quantity::float8, l.unit_cost, l.line_total
		FROM inventory.purchase_lines l JOIN inventory.materials m ON m.id=l.material_id WHERE l.purchase_id=$1::bigint ORDER BY m.name`, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	p.Lines = []purchaseLine{}
	for rows.Next() {
		var l purchaseLine
		if err := rows.Scan(&l.MaterialID, &l.MaterialName, &l.Unit, &l.Quantity, &l.UnitCost, &l.LineTotal); err != nil {
			httpx.Fail(w, err)
			return
		}
		p.Lines = append(p.Lines, l)
	}
	httpx.JSON(w, http.StatusOK, p)
}

type purchaseIn struct {
	SupplierID    string         `json:"supplier_id"`
	InvoiceNo     string         `json:"invoice_no"`
	PurchaseDate  string         `json:"purchase_date"`
	Note          string         `json:"note"`
	PaymentStatus string         `json:"payment_status"`
	Lines         []purchaseLine `json:"lines"`
}

// CreatePurchase saves the purchase, adds stock (ledger type 'purchase') and updates the weighted-average cost:
// new cost = (max(stock,0)*old cost + qty*unit cost) / (max(stock,0)+qty), rounded to whole paise.
func (h *Handler) CreatePurchase(w http.ResponseWriter, r *http.Request) {
	var in purchaseIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	var ok1, ok2 bool
	in.InvoiceNo, ok1 = clean(in.InvoiceNo, 40)
	in.Note, ok2 = clean(in.Note, 300)
	if !ok1 || !ok2 {
		httpx.Error(w, http.StatusBadRequest, "invoice number or note is too long")
		return
	}
	if in.PaymentStatus == "" {
		in.PaymentStatus = "paid"
	}
	if in.PaymentStatus != "paid" && in.PaymentStatus != "unpaid" && in.PaymentStatus != "partial" {
		httpx.Error(w, http.StatusBadRequest, "payment status must be paid, unpaid or partial")
		return
	}
	if in.PurchaseDate != "" && !validDate(in.PurchaseDate) {
		httpx.Error(w, http.StatusBadRequest, "purchase date must look like 2026-01-31")
		return
	}
	if in.SupplierID != "" && !httpx.IsID(in.SupplierID) {
		httpx.Error(w, http.StatusBadRequest, "invalid supplier")
		return
	}
	if len(in.Lines) == 0 || len(in.Lines) > 100 {
		httpx.Error(w, http.StatusBadRequest, "add between 1 and 100 items to the purchase")
		return
	}
	var total int64
	for i := range in.Lines {
		l := &in.Lines[i]
		l.Quantity = r3(l.Quantity)
		if !httpx.IsID(l.MaterialID) {
			httpx.Error(w, http.StatusBadRequest, "choose a material for every line")
			return
		}
		if !okNum(l.Quantity) || l.Quantity <= 0 {
			httpx.Error(w, http.StatusBadRequest, "quantity must be more than zero on every line")
			return
		}
		if l.UnitCost < 0 || l.UnitCost > 100000000000 {
			httpx.Error(w, http.StatusBadRequest, "unit cost cannot be negative")
			return
		}
		l.LineTotal = int64(r3(l.Quantity)*float64(l.UnitCost) + 0.5)
		total += l.LineTotal
	}
	ctx := r.Context()
	outlet := auth.OutletID(ctx)
	user := auth.FromContext(ctx).Subject
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(ctx)
	if in.SupplierID != "" {
		var n int
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM inventory.suppliers WHERE id=$1::bigint AND outlet_id=$2::bigint AND is_active`, in.SupplierID, outlet).Scan(&n); err != nil {
			httpx.Fail(w, err)
			return
		}
		if n == 0 {
			httpx.Error(w, http.StatusBadRequest, "supplier not found")
			return
		}
	}
	var pid string
	if err = tx.QueryRow(ctx, `INSERT INTO inventory.purchases (outlet_id, supplier_id, invoice_no, purchase_date, note, payment_status, total, created_by)
		VALUES ($1::bigint, NULLIF($2,'')::bigint, NULLIF($3,''), COALESCE(NULLIF($4,'')::date, (now() AT TIME ZONE 'Asia/Kolkata')::date), NULLIF($5,''), $6, $7, $8::bigint)
		RETURNING id::text`, outlet, in.SupplierID, in.InvoiceNo, in.PurchaseDate, in.Note, in.PaymentStatus, total, user).Scan(&pid); err != nil {
		httpx.Fail(w, err)
		return
	}
	for _, l := range in.Lines {
		// lock + validate the material (must be an active material of this outlet)
		var cur float64
		err = tx.QueryRow(ctx, `SELECT current_stock::float8 FROM inventory.materials WHERE id=$1::bigint AND outlet_id=$2::bigint AND is_active FOR UPDATE`, l.MaterialID, outlet).Scan(&cur)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				httpx.Error(w, http.StatusBadRequest, "one of the materials was not found")
				return
			}
			httpx.Fail(w, err)
			return
		}
		if _, err = tx.Exec(ctx, `INSERT INTO inventory.purchase_lines (purchase_id, material_id, quantity, unit_cost, line_total)
			VALUES ($1::bigint,$2::bigint,$3::numeric,$4,$5)`, pid, l.MaterialID, l.Quantity, l.UnitCost, l.LineTotal); err != nil {
			httpx.Fail(w, err)
			return
		}
		if _, err = tx.Exec(ctx, `UPDATE inventory.materials SET cost_per_unit = CASE
				WHEN GREATEST(current_stock,0) + $2::numeric > 0
				THEN round((GREATEST(current_stock,0) * cost_per_unit + $2::numeric * $3) / (GREATEST(current_stock,0) + $2::numeric))::bigint
				ELSE $3 END WHERE id=$1::bigint`, l.MaterialID, l.Quantity, l.UnitCost); err != nil {
			httpx.Fail(w, err)
			return
		}
		if _, err = move(ctx, tx, outlet, l.MaterialID, "purchase", l.Quantity, "purchase", pid, "", user); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	audit(ctx, tx, r, "inventory.purchase.create", "inv_purchase", pid, map[string]any{"total": total, "lines": len(in.Lines)})
	if err = tx.Commit(ctx); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": pid, "total": total})
}

// CancelPurchase marks the purchase cancelled and reverses its stock with 'adjustment' movements.
// The average cost is not rolled back (documented limitation).
func (h *Handler) CancelPurchase(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	outlet := auth.OutletID(ctx)
	user := auth.FromContext(ctx).Subject
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(ctx)
	var status string
	if err = tx.QueryRow(ctx, `SELECT status FROM inventory.purchases WHERE id=$1::bigint AND outlet_id=$2::bigint FOR UPDATE`, id, outlet).Scan(&status); err != nil {
		httpx.Fail(w, err)
		return
	}
	if status == "cancelled" {
		httpx.Error(w, http.StatusConflict, "this purchase is already cancelled")
		return
	}
	rows, err := tx.Query(ctx, `SELECT material_id::text, quantity::float8 FROM inventory.purchase_lines WHERE purchase_id=$1::bigint`, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	type ml struct {
		id  string
		qty float64
	}
	var lines []ml
	for rows.Next() {
		var l ml
		if err = rows.Scan(&l.id, &l.qty); err != nil {
			rows.Close()
			httpx.Fail(w, err)
			return
		}
		lines = append(lines, l)
	}
	rows.Close()
	for _, l := range lines {
		if _, err = move(ctx, tx, outlet, l.id, "adjustment", -l.qty, "purchase", id, "Purchase cancelled", user); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE inventory.purchases SET status='cancelled', cancelled_at=now() WHERE id=$1::bigint`, id); err != nil {
		httpx.Fail(w, err)
		return
	}
	audit(ctx, tx, r, "inventory.purchase.cancel", "inv_purchase", id, nil)
	if err = tx.Commit(ctx); err != nil {
		httpx.Fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
