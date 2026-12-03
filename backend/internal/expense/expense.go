// Package expense records outlet expenses (rent, gas, raw material ...) with categories and totals.
package expense

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Handler struct{ DB *pgxpool.Pool }

func New(db *pgxpool.Pool) *Handler { return &Handler{DB: db} }

var ist = time.FixedZone("IST", 5*3600+1800)

func today() time.Time {
	n := time.Now().In(ist)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

func parseDate(s string) (time.Time, bool) {
	t, err := time.Parse("2006-01-02", s)
	return t, err == nil
}

func isDup(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

func audit(ctx context.Context, db *pgxpool.Pool, action, entity, entityID string, meta any) {
	c := auth.FromContext(ctx)
	b, _ := json.Marshal(meta)
	_, _ = db.Exec(ctx, `INSERT INTO core.audit_logs (brand_id, outlet_id, user_id, action, entity, entity_id, meta)
		VALUES (NULLIF($1,'')::bigint, $2::bigint, NULLIF($3,'')::bigint, $4, $5, $6, $7::jsonb)`,
		c.BrandID, auth.OutletID(ctx), c.Subject, action, entity, entityID, string(b))
}

var defaultCategories = []string{"Rent", "Electricity", "Gas", "Raw material", "Salary", "Repairs", "Marketing", "Other"}

// ======================= categories =======================

type category struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	IsActive bool   `json:"is_active"`
	Used     int    `json:"used"`
}

func (h *Handler) ListCategories(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	outlet := auth.OutletID(ctx)
	var n int
	if err := h.DB.QueryRow(ctx, `SELECT count(*) FROM finance.expense_categories WHERE outlet_id=$1::bigint`, outlet).Scan(&n); err != nil {
		httpx.Fail(w, err)
		return
	}
	if n == 0 { // seed defaults lazily
		for _, name := range defaultCategories {
			if _, err := h.DB.Exec(ctx, `INSERT INTO finance.expense_categories (outlet_id, name) VALUES ($1::bigint,$2) ON CONFLICT DO NOTHING`, outlet, name); err != nil {
				httpx.Fail(w, err)
				return
			}
		}
	}
	rows, err := h.DB.Query(ctx, `
		SELECT c.id::text, c.name, c.is_active, (SELECT count(*) FROM finance.expenses e WHERE e.category_id=c.id)
		FROM finance.expense_categories c WHERE c.outlet_id=$1::bigint ORDER BY c.is_active DESC, lower(c.name)`, outlet)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []category{}
	for rows.Next() {
		var c category
		if err := rows.Scan(&c.ID, &c.Name, &c.IsActive, &c.Used); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, c)
	}
	httpx.JSON(w, http.StatusOK, out)
}

type categoryIn struct {
	Name     string `json:"name"`
	IsActive *bool  `json:"is_active"`
}

func (in *categoryIn) valid(w http.ResponseWriter) bool {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 60 {
		httpx.Error(w, http.StatusBadRequest, "category name is required (max 60 characters)")
		return false
	}
	return true
}

func (h *Handler) CreateCategory(w http.ResponseWriter, r *http.Request) {
	var in categoryIn
	if !httpx.Decode(w, r, &in) || !in.valid(w) {
		return
	}
	var id string
	err := h.DB.QueryRow(r.Context(), `INSERT INTO finance.expense_categories (outlet_id, name) VALUES ($1::bigint,$2) RETURNING id::text`,
		auth.OutletID(r.Context()), in.Name).Scan(&id)
	if err != nil {
		if isDup(err) {
			httpx.Error(w, http.StatusConflict, "a category with this name already exists")
			return
		}
		httpx.Fail(w, err)
		return
	}
	audit(r.Context(), h.DB, "expense_category.create", "expense_category", id, map[string]any{"name": in.Name})
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (h *Handler) UpdateCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in categoryIn
	if !httpx.Decode(w, r, &in) || !in.valid(w) {
		return
	}
	active := true
	if in.IsActive != nil {
		active = *in.IsActive
	}
	tag, err := h.DB.Exec(r.Context(), `UPDATE finance.expense_categories SET name=$3, is_active=$4 WHERE id=$1::bigint AND outlet_id=$2::bigint`,
		id, auth.OutletID(r.Context()), in.Name, active)
	if err != nil {
		if isDup(err) {
			httpx.Error(w, http.StatusConflict, "a category with this name already exists")
			return
		}
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	audit(r.Context(), h.DB, "expense_category.update", "expense_category", id, map[string]any{"name": in.Name, "is_active": active})
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) DeleteCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	outlet := auth.OutletID(r.Context())
	var n int
	if err := h.DB.QueryRow(r.Context(), `SELECT count(*) FROM finance.expenses WHERE category_id=$1::bigint AND outlet_id=$2::bigint`, id, outlet).Scan(&n); err != nil {
		httpx.Fail(w, err)
		return
	}
	if n > 0 {
		httpx.Error(w, http.StatusConflict, "this category has expenses. Turn it off instead of deleting it")
		return
	}
	tag, err := h.DB.Exec(r.Context(), `DELETE FROM finance.expense_categories WHERE id=$1::bigint AND outlet_id=$2::bigint`, id, outlet)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	audit(r.Context(), h.DB, "expense_category.delete", "expense_category", id, nil)
	w.WriteHeader(http.StatusNoContent)
}

// ======================= expenses =======================

type expense struct {
	ID           string `json:"id"`
	CategoryID   string `json:"category_id"`
	CategoryName string `json:"category_name"`
	Date         string `json:"expense_date"`
	Amount       int64  `json:"amount"`
	PaidVia      string `json:"paid_via"`
	Note         string `json:"note"`
	CreatedBy    string `json:"created_by_name"`
}

// dateRange reads from/to (default: this month so far) and validates them.
func dateRange(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	t := today()
	from := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	to := t
	if s := r.URL.Query().Get("from"); s != "" {
		d, ok := parseDate(s)
		if !ok {
			httpx.Error(w, http.StatusBadRequest, "from must be a date like 2026-05-31")
			return "", "", false
		}
		from = d
	}
	if s := r.URL.Query().Get("to"); s != "" {
		d, ok := parseDate(s)
		if !ok {
			httpx.Error(w, http.StatusBadRequest, "to must be a date like 2026-05-31")
			return "", "", false
		}
		to = d
	}
	if to.Before(from) {
		httpx.Error(w, http.StatusBadRequest, "the end date is before the start date")
		return "", "", false
	}
	if to.Sub(from) > 366*24*time.Hour {
		httpx.Error(w, http.StatusBadRequest, "choose a range of at most one year")
		return "", "", false
	}
	return from.Format("2006-01-02"), to.Format("2006-01-02"), true
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	from, to, ok := dateRange(w, r)
	if !ok {
		return
	}
	cat := r.URL.Query().Get("category_id")
	if cat != "" && !httpx.IsID(cat) {
		httpx.Error(w, http.StatusBadRequest, "invalid category")
		return
	}
	rows, err := h.DB.Query(r.Context(), `
		SELECT e.id::text, e.category_id::text, c.name, to_char(e.expense_date,'YYYY-MM-DD'), e.amount,
		       COALESCE(e.paid_via,''), COALESCE(e.note,''), COALESCE(u.name,'')
		FROM finance.expenses e JOIN finance.expense_categories c ON c.id=e.category_id LEFT JOIN core.users u ON u.id=e.created_by
		WHERE e.outlet_id=$1::bigint AND e.expense_date BETWEEN $2::date AND $3::date
		  AND ($4='' OR e.category_id::text=$4)
		ORDER BY e.expense_date DESC, e.created_at DESC LIMIT 1000`, auth.OutletID(r.Context()), from, to, cat)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	items := []expense{}
	var total int64
	for rows.Next() {
		var e expense
		if err := rows.Scan(&e.ID, &e.CategoryID, &e.CategoryName, &e.Date, &e.Amount, &e.PaidVia, &e.Note, &e.CreatedBy); err != nil {
			httpx.Fail(w, err)
			return
		}
		total += e.Amount
		items = append(items, e)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"from": from, "to": to, "items": items, "total": total})
}

type expenseIn struct {
	CategoryID string `json:"category_id"`
	Date       string `json:"expense_date"`
	Amount     int64  `json:"amount"`
	PaidVia    string `json:"paid_via"`
	Note       string `json:"note"`
}

func (in *expenseIn) valid(w http.ResponseWriter) (time.Time, bool) {
	in.Note = strings.TrimSpace(in.Note)
	in.PaidVia = strings.ToLower(strings.TrimSpace(in.PaidVia))
	d, ok := parseDate(in.Date)
	switch {
	case !httpx.IsID(in.CategoryID):
		httpx.Error(w, http.StatusBadRequest, "choose a category")
	case !ok:
		httpx.Error(w, http.StatusBadRequest, "date must look like 2026-05-31")
	case d.After(today()):
		httpx.Error(w, http.StatusBadRequest, "the date cannot be in the future")
	case in.Amount <= 0 || in.Amount > 100000000000:
		httpx.Error(w, http.StatusBadRequest, "amount must be more than zero")
	case in.PaidVia != "" && in.PaidVia != "cash" && in.PaidVia != "upi" && in.PaidVia != "bank" && in.PaidVia != "card":
		httpx.Error(w, http.StatusBadRequest, "paid via must be cash, upi, bank or card")
	case len(in.Note) > 500:
		httpx.Error(w, http.StatusBadRequest, "note is too long (max 500 characters)")
	default:
		return d, true
	}
	return d, false
}

// categoryOK checks the category belongs to this outlet.
func (h *Handler) categoryOK(w http.ResponseWriter, r *http.Request, id string) bool {
	var active bool
	err := h.DB.QueryRow(r.Context(), `SELECT is_active FROM finance.expense_categories WHERE id=$1::bigint AND outlet_id=$2::bigint`,
		id, auth.OutletID(r.Context())).Scan(&active)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "this category does not exist")
		return false
	}
	return true
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var in expenseIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	d, ok := in.valid(w)
	if !ok || !h.categoryOK(w, r, in.CategoryID) {
		return
	}
	var id string
	err := h.DB.QueryRow(r.Context(), `
		INSERT INTO finance.expenses (outlet_id, category_id, expense_date, amount, paid_via, note, created_by)
		VALUES ($1::bigint,$2::bigint,$3::date,$4,NULLIF($5,''),NULLIF($6,''),$7::bigint) RETURNING id::text`,
		auth.OutletID(r.Context()), in.CategoryID, d.Format("2006-01-02"), in.Amount, in.PaidVia, in.Note,
		auth.FromContext(r.Context()).Subject).Scan(&id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	audit(r.Context(), h.DB, "expense.create", "expense", id, map[string]any{"amount": in.Amount, "date": in.Date, "category_id": in.CategoryID})
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in expenseIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	d, ok := in.valid(w)
	if !ok || !h.categoryOK(w, r, in.CategoryID) {
		return
	}
	var oldAmount int64
	var oldDate string
	if err := h.DB.QueryRow(r.Context(), `SELECT amount, to_char(expense_date,'YYYY-MM-DD') FROM finance.expenses WHERE id=$1::bigint AND outlet_id=$2::bigint`,
		id, auth.OutletID(r.Context())).Scan(&oldAmount, &oldDate); err != nil {
		httpx.Fail(w, err)
		return
	}
	if _, err := h.DB.Exec(r.Context(), `
		UPDATE finance.expenses SET category_id=$3::bigint, expense_date=$4::date, amount=$5, paid_via=NULLIF($6,''), note=NULLIF($7,'')
		WHERE id=$1::bigint AND outlet_id=$2::bigint`,
		id, auth.OutletID(r.Context()), in.CategoryID, d.Format("2006-01-02"), in.Amount, in.PaidVia, in.Note); err != nil {
		httpx.Fail(w, err)
		return
	}
	audit(r.Context(), h.DB, "expense.update", "expense", id, map[string]any{"old_amount": oldAmount, "old_date": oldDate, "amount": in.Amount, "date": in.Date})
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var amount int64
	var date string
	err := h.DB.QueryRow(r.Context(), `DELETE FROM finance.expenses WHERE id=$1::bigint AND outlet_id=$2::bigint RETURNING amount, to_char(expense_date,'YYYY-MM-DD')`,
		id, auth.OutletID(r.Context())).Scan(&amount, &date)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	audit(r.Context(), h.DB, "expense.delete", "expense", id, map[string]any{"amount": amount, "date": date})
	w.WriteHeader(http.StatusNoContent)
}

// ======================= summary =======================

type bucket struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Total int64  `json:"total"`
	Count int    `json:"count"`
}

func (h *Handler) Summary(w http.ResponseWriter, r *http.Request) {
	from, to, ok := dateRange(w, r)
	if !ok {
		return
	}
	outlet := auth.OutletID(r.Context())
	run := func(q string) ([]bucket, error) {
		rows, err := h.DB.Query(r.Context(), q, outlet, from, to)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []bucket{}
		for rows.Next() {
			var b bucket
			if err := rows.Scan(&b.Key, &b.Name, &b.Total, &b.Count); err != nil {
				return nil, err
			}
			out = append(out, b)
		}
		return out, rows.Err()
	}
	where := ` WHERE e.outlet_id=$1::bigint AND e.expense_date BETWEEN $2::date AND $3::date`
	byCat, err := run(`SELECT c.id::text, c.name, sum(e.amount)::bigint, count(*)::int FROM finance.expenses e
		JOIN finance.expense_categories c ON c.id=e.category_id` + where + ` GROUP BY c.id, c.name ORDER BY 3 DESC`)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	byDay, err := run(`SELECT to_char(e.expense_date,'YYYY-MM-DD'), to_char(e.expense_date,'DD Mon'), sum(e.amount)::bigint, count(*)::int
		FROM finance.expenses e` + where + ` GROUP BY e.expense_date ORDER BY e.expense_date`)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	byMonth, err := run(`SELECT to_char(e.expense_date,'YYYY-MM'), to_char(e.expense_date,'Mon YYYY'), sum(e.amount)::bigint, count(*)::int
		FROM finance.expenses e` + where + ` GROUP BY 1, 2 ORDER BY 1`)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	var total int64
	for _, b := range byCat {
		total += b.Total
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"from": from, "to": to, "total": total,
		"by_category": byCat, "by_day": byDay, "by_month": byMonth})
}
