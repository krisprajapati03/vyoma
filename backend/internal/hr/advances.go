package hr

import (
	"net/http"
	"strings"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
)

type advance struct {
	ID           string `json:"id"`
	EmployeeID   string `json:"employee_id"`
	EmployeeName string `json:"employee_name"`
	Date         string `json:"advance_date"`
	Amount       int64  `json:"amount"`
	Recovered    int64  `json:"recovered"`
	Outstanding  int64  `json:"outstanding"`
	Note         string `json:"note"`
}

func (h *Handler) ListAdvances(w http.ResponseWriter, r *http.Request) {
	emp := r.URL.Query().Get("employee_id")
	if emp != "" && !httpx.IsID(emp) {
		bad(w, "invalid employee")
		return
	}
	open := r.URL.Query().Get("open") == "1"
	rows, err := h.DB.Query(r.Context(), `
		SELECT a.id::text, a.employee_id::text, e.name, to_char(a.advance_date,'YYYY-MM-DD'), a.amount, a.recovered,
		       a.amount-a.recovered, COALESCE(a.note,'')
		FROM hr.salary_advances a JOIN hr.employees e ON e.id=a.employee_id
		WHERE a.outlet_id=$1::bigint AND ($2='' OR a.employee_id::text=$2) AND (NOT $3 OR a.amount>a.recovered)
		ORDER BY a.advance_date DESC, a.created_at DESC LIMIT 1000`, auth.OutletID(r.Context()), emp, open)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []advance{}
	for rows.Next() {
		var a advance
		if err := rows.Scan(&a.ID, &a.EmployeeID, &a.EmployeeName, &a.Date, &a.Amount, &a.Recovered, &a.Outstanding, &a.Note); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, a)
	}
	httpx.JSON(w, http.StatusOK, out)
}

type balance struct {
	EmployeeID  string `json:"employee_id"`
	Name        string `json:"name"`
	Given       int64  `json:"given"`
	Recovered   int64  `json:"recovered"`
	Outstanding int64  `json:"outstanding"`
}

// Balances shows what each employee still owes from advances.
func (h *Handler) Balances(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.Query(r.Context(), `
		SELECT e.id::text, e.name, sum(a.amount)::bigint, sum(a.recovered)::bigint, sum(a.amount-a.recovered)::bigint
		FROM hr.salary_advances a JOIN hr.employees e ON e.id=a.employee_id
		WHERE a.outlet_id=$1::bigint GROUP BY e.id, e.name
		ORDER BY sum(a.amount-a.recovered) DESC, lower(e.name)`, auth.OutletID(r.Context()))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []balance{}
	var total int64
	for rows.Next() {
		var b balance
		if err := rows.Scan(&b.EmployeeID, &b.Name, &b.Given, &b.Recovered, &b.Outstanding); err != nil {
			httpx.Fail(w, err)
			return
		}
		total += b.Outstanding
		out = append(out, b)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"employees": out, "total_outstanding": total})
}

type advanceIn struct {
	EmployeeID string `json:"employee_id"`
	Date       string `json:"advance_date"`
	Amount     int64  `json:"amount"`
	Note       string `json:"note"`
}

func (in *advanceIn) valid(w http.ResponseWriter) bool {
	in.Note = strings.TrimSpace(in.Note)
	d, ok := parseDate(in.Date)
	switch {
	case !httpx.IsID(in.EmployeeID):
		bad(w, "choose an employee")
	case !ok:
		bad(w, "date must look like 2026-05-31")
	case d.After(today()):
		bad(w, "the date cannot be in the future")
	case in.Amount <= 0 || in.Amount > 100000000000:
		bad(w, "amount must be more than zero")
	case len(in.Note) > 300:
		bad(w, "note is too long (max 300 characters)")
	default:
		return true
	}
	return false
}

func (h *Handler) CreateAdvance(w http.ResponseWriter, r *http.Request) {
	var in advanceIn
	if !httpx.Decode(w, r, &in) || !in.valid(w) {
		return
	}
	if !h.employeeExists(r.Context(), in.EmployeeID) {
		bad(w, "this employee does not exist")
		return
	}
	var id string
	err := h.DB.QueryRow(r.Context(), `
		INSERT INTO hr.salary_advances (outlet_id, employee_id, advance_date, amount, note, created_by)
		VALUES ($1::bigint,$2::bigint,$3::date,$4,NULLIF($5,''),$6::bigint) RETURNING id::text`,
		auth.OutletID(r.Context()), in.EmployeeID, in.Date, in.Amount, in.Note, auth.FromContext(r.Context()).Subject).Scan(&id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	audit(r.Context(), h.DB, "advance.create", "salary_advance", id, map[string]any{"employee_id": in.EmployeeID, "amount": in.Amount})
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (h *Handler) UpdateAdvance(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in advanceIn
	if !httpx.Decode(w, r, &in) || !in.valid(w) {
		return
	}
	var recovered int64
	var emp string
	if err := h.DB.QueryRow(r.Context(), `SELECT recovered, employee_id::text FROM hr.salary_advances WHERE id=$1::bigint AND outlet_id=$2::bigint`,
		id, auth.OutletID(r.Context())).Scan(&recovered, &emp); err != nil {
		httpx.Fail(w, err)
		return
	}
	if emp != in.EmployeeID {
		bad(w, "the employee of an advance cannot be changed")
		return
	}
	if in.Amount < recovered {
		bad(w, "amount cannot be less than what is already recovered")
		return
	}
	if _, err := h.DB.Exec(r.Context(), `UPDATE hr.salary_advances SET advance_date=$3::date, amount=$4, note=NULLIF($5,'') WHERE id=$1::bigint AND outlet_id=$2::bigint`,
		id, auth.OutletID(r.Context()), in.Date, in.Amount, in.Note); err != nil {
		httpx.Fail(w, err)
		return
	}
	audit(r.Context(), h.DB, "advance.update", "salary_advance", id, map[string]any{"amount": in.Amount})
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) DeleteAdvance(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var recovered int64
	if err := h.DB.QueryRow(r.Context(), `SELECT recovered FROM hr.salary_advances WHERE id=$1::bigint AND outlet_id=$2::bigint`,
		id, auth.OutletID(r.Context())).Scan(&recovered); err != nil {
		httpx.Fail(w, err)
		return
	}
	if recovered > 0 {
		httpx.Error(w, http.StatusConflict, "part of this advance is already recovered, so it cannot be deleted")
		return
	}
	if _, err := h.DB.Exec(r.Context(), `DELETE FROM hr.salary_advances WHERE id=$1::bigint AND outlet_id=$2::bigint`, id, auth.OutletID(r.Context())); err != nil {
		httpx.Fail(w, err)
		return
	}
	audit(r.Context(), h.DB, "advance.delete", "salary_advance", id, nil)
	w.WriteHeader(http.StatusNoContent)
}
