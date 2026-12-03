package hr

import (
	"net/http"
	"strings"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
)

type employee struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Phone       string  `json:"phone"`
	Designation string  `json:"designation"`
	JoiningDate string  `json:"joining_date"`
	SalaryType  string  `json:"salary_type"`
	BaseSalary  int64   `json:"base_salary"`
	UserID      *string `json:"user_id"`
	UserName    string  `json:"user_name"`
	IsActive    bool    `json:"is_active"`
	Notes       string  `json:"notes"`
}

const empSelect = `SELECT e.id::text, e.name, COALESCE(e.phone,''), COALESCE(e.designation,''),
	COALESCE(to_char(e.joining_date,'YYYY-MM-DD'),''), e.salary_type, e.base_salary, e.user_id::text,
	COALESCE(u.name,''), e.is_active, COALESCE(e.notes,'')
	FROM hr.employees e LEFT JOIN core.users u ON u.id=e.user_id `

func (h *Handler) ListEmployees(w http.ResponseWriter, r *http.Request) {
	q := "%" + strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q"))) + "%"
	active := r.URL.Query().Get("active") // "", "1", "0"
	rows, err := h.DB.Query(r.Context(), empSelect+`
		WHERE e.outlet_id=$1::bigint
		  AND (lower(e.name) LIKE $2 OR lower(COALESCE(e.phone,'')) LIKE $2 OR lower(COALESCE(e.designation,'')) LIKE $2)
		  AND ($3='' OR ($3='1' AND e.is_active) OR ($3='0' AND NOT e.is_active))
		ORDER BY e.is_active DESC, lower(e.name)`, auth.OutletID(r.Context()), q, active)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []employee{}
	for rows.Next() {
		var e employee
		if err := rows.Scan(&e.ID, &e.Name, &e.Phone, &e.Designation, &e.JoiningDate, &e.SalaryType, &e.BaseSalary,
			&e.UserID, &e.UserName, &e.IsActive, &e.Notes); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, e)
	}
	httpx.JSON(w, http.StatusOK, out)
}

type employeeIn struct {
	Name        string  `json:"name"`
	Phone       string  `json:"phone"`
	Designation string  `json:"designation"`
	JoiningDate string  `json:"joining_date"`
	SalaryType  string  `json:"salary_type"`
	BaseSalary  int64   `json:"base_salary"`
	UserID      *string `json:"user_id"`
	IsActive    *bool   `json:"is_active"`
	Notes       string  `json:"notes"`
}

func (h *Handler) validEmployee(w http.ResponseWriter, r *http.Request, in *employeeIn) bool {
	in.Name = strings.TrimSpace(in.Name)
	in.Phone = strings.TrimSpace(in.Phone)
	in.Designation = strings.TrimSpace(in.Designation)
	in.Notes = strings.TrimSpace(in.Notes)
	switch {
	case in.Name == "" || len(in.Name) > 100:
		bad(w, "name is required (max 100 characters)")
	case in.Phone != "" && !phoneRe.MatchString(in.Phone):
		bad(w, "enter a valid phone number")
	case len(in.Designation) > 60:
		bad(w, "designation is too long (max 60 characters)")
	case in.SalaryType != "monthly" && in.SalaryType != "daily":
		bad(w, "salary type must be monthly or daily")
	case in.BaseSalary < 0 || in.BaseSalary > 100000000000:
		bad(w, "salary cannot be negative")
	case len(in.Notes) > 1000:
		bad(w, "notes are too long (max 1000 characters)")
	default:
		if in.JoiningDate != "" {
			d, ok := parseDate(in.JoiningDate)
			if !ok {
				bad(w, "joining date must look like 2026-05-31")
				return false
			}
			if d.After(today()) {
				bad(w, "joining date cannot be in the future")
				return false
			}
		}
		if in.UserID != nil && *in.UserID == "" {
			in.UserID = nil
		}
		if in.UserID != nil {
			if !httpx.IsID(*in.UserID) {
				bad(w, "invalid login user")
				return false
			}
			var n int
			err := h.DB.QueryRow(r.Context(), `SELECT count(*) FROM core.users WHERE id=$1::bigint AND brand_id=$2::bigint`,
				*in.UserID, auth.FromContext(r.Context()).BrandID).Scan(&n)
			if err != nil || n == 0 {
				bad(w, "this login user does not exist")
				return false
			}
		}
		return true
	}
	return false
}

func (h *Handler) CreateEmployee(w http.ResponseWriter, r *http.Request) {
	var in employeeIn
	if !httpx.Decode(w, r, &in) || !h.validEmployee(w, r, &in) {
		return
	}
	active := true
	if in.IsActive != nil {
		active = *in.IsActive
	}
	var id string
	err := h.DB.QueryRow(r.Context(), `
		INSERT INTO hr.employees (outlet_id, user_id, name, phone, designation, joining_date, salary_type, base_salary, is_active, notes)
		VALUES ($1::bigint,$2::bigint,$3,NULLIF($4,''),NULLIF($5,''),NULLIF($6,'')::date,$7,$8,$9,NULLIF($10,'')) RETURNING id::text`,
		auth.OutletID(r.Context()), in.UserID, in.Name, in.Phone, in.Designation, in.JoiningDate, in.SalaryType, in.BaseSalary, active, in.Notes).Scan(&id)
	if err != nil {
		if isDup(err) {
			httpx.Error(w, http.StatusConflict, "this login user is already linked to another employee")
			return
		}
		httpx.Fail(w, err)
		return
	}
	audit(r.Context(), h.DB, "employee.create", "employee", id, map[string]any{"name": in.Name})
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (h *Handler) UpdateEmployee(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in employeeIn
	if !httpx.Decode(w, r, &in) || !h.validEmployee(w, r, &in) {
		return
	}
	active := true
	if in.IsActive != nil {
		active = *in.IsActive
	}
	tag, err := h.DB.Exec(r.Context(), `
		UPDATE hr.employees SET user_id=$3::bigint, name=$4, phone=NULLIF($5,''), designation=NULLIF($6,''),
		  joining_date=NULLIF($7,'')::date, salary_type=$8, base_salary=$9, is_active=$10, notes=NULLIF($11,'')
		WHERE id=$1::bigint AND outlet_id=$2::bigint`,
		id, auth.OutletID(r.Context()), in.UserID, in.Name, in.Phone, in.Designation, in.JoiningDate, in.SalaryType, in.BaseSalary, active, in.Notes)
	if err != nil {
		if isDup(err) {
			httpx.Error(w, http.StatusConflict, "this login user is already linked to another employee")
			return
		}
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	audit(r.Context(), h.DB, "employee.update", "employee", id, map[string]any{"name": in.Name, "is_active": active, "base_salary": in.BaseSalary})
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) DeleteEmployee(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var used int
	if err := h.DB.QueryRow(r.Context(), `
		SELECT (SELECT count(*) FROM hr.attendance WHERE employee_id=$1::bigint)
		     + (SELECT count(*) FROM hr.salary_advances WHERE employee_id=$1::bigint)
		     + (SELECT count(*) FROM hr.payroll_lines WHERE employee_id=$1::bigint)`, id).Scan(&used); err != nil {
		httpx.Fail(w, err)
		return
	}
	if used > 0 {
		httpx.Error(w, http.StatusConflict, "this employee has attendance or salary records. Mark them inactive instead of deleting")
		return
	}
	tag, err := h.DB.Exec(r.Context(), `DELETE FROM hr.employees WHERE id=$1::bigint AND outlet_id=$2::bigint`, id, auth.OutletID(r.Context()))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	audit(r.Context(), h.DB, "employee.delete", "employee", id, nil)
	w.WriteHeader(http.StatusNoContent)
}

// ListLoginUsers lists users of the brand who can be linked to an employee.
func (h *Handler) ListLoginUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.Query(r.Context(), `
		SELECT u.id::text, u.name FROM core.users u
		WHERE u.brand_id=$1::bigint AND u.is_active
		ORDER BY lower(u.name)`, auth.FromContext(r.Context()).BrandID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	type u struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	out := []u{}
	for rows.Next() {
		var x u
		if err := rows.Scan(&x.ID, &x.Name); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, x)
	}
	httpx.JSON(w, http.StatusOK, out)
}
