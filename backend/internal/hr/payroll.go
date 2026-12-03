package hr

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5"
)

type line struct {
	ID               string  `json:"id"`
	EmployeeID       string  `json:"employee_id"`
	EmployeeName     string  `json:"employee_name"`
	Designation      string  `json:"designation"`
	Month            string  `json:"month"`
	Status           string  `json:"status"`
	SalaryType       string  `json:"salary_type"`
	BaseSalary       int64   `json:"base_salary"`
	DaysInMonth      int     `json:"days_in_month"`
	PresentDays      int     `json:"present_days"`
	HalfDays         int     `json:"half_days"`
	LeaveDays        int     `json:"leave_days"`
	AbsentDays       int     `json:"absent_days"`
	UnmarkedDays     int     `json:"unmarked_days"`
	PayableDays      float64 `json:"payable_days"`
	BasePay          int64   `json:"base_pay"`
	Bonus            int64   `json:"bonus"`
	Deductions       int64   `json:"deductions"`
	AdvanceRecovery  int64   `json:"advance_recovery"`
	NetPay           int64   `json:"net_pay"`
	Note             string  `json:"note"`
	PaidOn           string  `json:"paid_on"`
	PaidVia          string  `json:"paid_via"`
	ExpenseID        *string `json:"expense_id"`
	AdvanceOutstand  int64   `json:"advance_outstanding"` // what the employee still owes right now
	payableUnitsLoad int
}

const lineSelect = `SELECT l.id::text, l.employee_id::text, e.name, COALESCE(e.designation,''), to_char(l.month,'YYYY-MM'),
	l.status, l.salary_type, l.base_salary, l.days_in_month, l.present_days, l.half_days, l.leave_days, l.absent_days,
	l.unmarked_days, l.payable_units, l.base_pay, l.bonus, l.deductions, l.advance_recovery, l.net_pay, COALESCE(l.note,''),
	COALESCE(to_char(l.paid_on,'YYYY-MM-DD'),''), COALESCE(l.paid_via,''), l.expense_id::text,
	COALESCE((SELECT sum(a.amount-a.recovered) FROM hr.salary_advances a WHERE a.employee_id=l.employee_id),0)::bigint
	FROM hr.payroll_lines l JOIN hr.employees e ON e.id=l.employee_id `

func scanLine(row pgx.Row) (line, error) {
	var l line
	err := row.Scan(&l.ID, &l.EmployeeID, &l.EmployeeName, &l.Designation, &l.Month, &l.Status, &l.SalaryType, &l.BaseSalary,
		&l.DaysInMonth, &l.PresentDays, &l.HalfDays, &l.LeaveDays, &l.AbsentDays, &l.UnmarkedDays, &l.payableUnitsLoad,
		&l.BasePay, &l.Bonus, &l.Deductions, &l.AdvanceRecovery, &l.NetPay, &l.Note, &l.PaidOn, &l.PaidVia, &l.ExpenseID, &l.AdvanceOutstand)
	l.PayableDays = float64(l.payableUnitsLoad) / 2
	return l, err
}

// ListPayroll returns the payroll lines of one month (?month=YYYY-MM).
func (h *Handler) ListPayroll(w http.ResponseWriter, r *http.Request) {
	ms := r.URL.Query().Get("month")
	if ms == "" {
		ms = today().Format("2006-01")
	}
	m, ok := parseMonth(ms)
	if !ok {
		bad(w, "month must look like 2026-05")
		return
	}
	rows, err := h.DB.Query(r.Context(), lineSelect+`WHERE l.outlet_id=$1::bigint AND l.month=$2::date ORDER BY lower(e.name)`,
		auth.OutletID(r.Context()), m.Format("2006-01-02"))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	lines := []line{}
	var net, paid, drafts int64
	for rows.Next() {
		l, err := scanLine(rows)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		net += l.NetPay
		if l.Status == "paid" {
			paid += l.NetPay
		} else {
			drafts++
		}
		lines = append(lines, l)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"month": ms, "days_in_month": daysIn(m), "lines": lines,
		"total_net": net, "total_paid": paid, "draft_count": drafts})
}

// GetPayslip returns one line with the employee and outlet details printed on the payslip.
func (h *Handler) GetPayslip(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	l, err := scanLine(h.DB.QueryRow(r.Context(), lineSelect+`WHERE l.id=$1::bigint AND l.outlet_id=$2::bigint`, id, auth.OutletID(r.Context())))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	var brand, outlet, addr, phone, empPhone, joined string
	err = h.DB.QueryRow(r.Context(), `
		SELECT COALESCE(b.name,''), o.name, trim(COALESCE(o.address,'') || ' ' || COALESCE(o.city,'')), COALESCE(o.phone,''),
		       COALESCE(e.phone,''), COALESCE(to_char(e.joining_date,'DD Mon YYYY'),'')
		FROM core.outlets o JOIN core.brands b ON b.id=o.brand_id, hr.employees e
		WHERE o.id=$1::bigint AND e.id=$2::bigint`, auth.OutletID(r.Context()), l.EmployeeID).Scan(&brand, &outlet, &addr, &phone, &empPhone, &joined)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"line": l, "brand_name": brand, "outlet_name": outlet,
		"outlet_address": addr, "outlet_phone": phone, "employee_phone": empPhone, "joining_date": joined})
}

type generateIn struct {
	Month   string `json:"month"`
	Refresh bool   `json:"refresh"` // recompute attendance on lines that are still draft
}

type attCounts struct{ present, half, leave, absent int }

// Generate creates draft payroll lines for every active employee of the month.
func (h *Handler) Generate(w http.ResponseWriter, r *http.Request) {
	var in generateIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	m, ok := parseMonth(in.Month)
	if !ok {
		bad(w, "month must look like 2026-05")
		return
	}
	t := today()
	if m.After(time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)) {
		bad(w, "you cannot run payroll for a future month")
		return
	}
	ctx := r.Context()
	outlet := auth.OutletID(ctx)
	dim := daysIn(m)
	first := m.Format("2006-01-02")
	end := m.AddDate(0, 1, -1).Format("2006-01-02")

	tx, err := h.DB.Begin(ctx)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(ctx)

	// attendance counts per employee
	counts := map[string]*attCounts{}
	arows, err := tx.Query(ctx, `SELECT employee_id::text, status, count(*)::int FROM hr.attendance
		WHERE outlet_id=$1::bigint AND att_date BETWEEN $2::date AND $3::date GROUP BY 1,2`, outlet, first, end)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	for arows.Next() {
		var id, st string
		var n int
		if err := arows.Scan(&id, &st, &n); err != nil {
			arows.Close()
			httpx.Fail(w, err)
			return
		}
		c := counts[id]
		if c == nil {
			c = &attCounts{}
			counts[id] = c
		}
		switch st {
		case "present":
			c.present = n
		case "half_day":
			c.half = n
		case "leave":
			c.leave = n
		case "absent":
			c.absent = n
		}
	}
	arows.Close()

	type emp struct {
		id, typ string
		base    int64
	}
	var emps []emp
	erows, err := tx.Query(ctx, `SELECT id::text, salary_type, base_salary FROM hr.employees
		WHERE outlet_id=$1::bigint AND is_active AND (joining_date IS NULL OR joining_date <= $2::date) ORDER BY lower(name)`, outlet, end)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	for erows.Next() {
		var e emp
		if err := erows.Scan(&e.id, &e.typ, &e.base); err != nil {
			erows.Close()
			httpx.Fail(w, err)
			return
		}
		emps = append(emps, e)
	}
	erows.Close()

	created, refreshed := 0, 0
	for _, e := range emps {
		c := counts[e.id]
		if c == nil {
			c = &attCounts{}
		}
		unmarked := dim - (c.present + c.half + c.leave + c.absent)
		calc := Calc(CalcIn{SalaryType: e.typ, BaseSalary: e.base, DaysInMonth: dim, Present: c.present, HalfDays: c.half, Leave: c.leave})
		tag, err := tx.Exec(ctx, `
			INSERT INTO hr.payroll_lines (outlet_id, employee_id, month, salary_type, base_salary, days_in_month, present_days, half_days,
			  leave_days, absent_days, unmarked_days, payable_units, base_pay, net_pay, created_by)
			VALUES ($1::bigint,$2::bigint,$3::date,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$13,$14::bigint)
			ON CONFLICT (employee_id, month) DO NOTHING`,
			outlet, e.id, first, e.typ, e.base, dim, c.present, c.half, c.leave, c.absent, unmarked, calc.PayableUnits, calc.BasePay,
			auth.FromContext(ctx).Subject)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		if tag.RowsAffected() > 0 {
			created++
			continue
		}
		if in.Refresh {
			// keep bonus/deductions; shrink recovery/deductions if the new base pay can no longer carry them
			tag, err := tx.Exec(ctx, `
				UPDATE hr.payroll_lines SET salary_type=$3, base_salary=$4, days_in_month=$5, present_days=$6, half_days=$7, leave_days=$8,
				  absent_days=$9, unmarked_days=$10, payable_units=$11, base_pay=$12,
				  deductions=LEAST(deductions, $12 + bonus),
				  advance_recovery=LEAST(advance_recovery, $12 + bonus - LEAST(deductions, $12 + bonus)),
				  net_pay=$12 + bonus - LEAST(deductions, $12 + bonus)
				        - LEAST(advance_recovery, $12 + bonus - LEAST(deductions, $12 + bonus))
				WHERE employee_id=$1::bigint AND month=$2::date AND status='draft'`,
				e.id, first, e.typ, e.base, dim, c.present, c.half, c.leave, c.absent, unmarked, calc.PayableUnits, calc.BasePay)
			if err != nil {
				httpx.Fail(w, err)
				return
			}
			refreshed += int(tag.RowsAffected())
		}
	}
	if err := tx.Commit(ctx); err != nil {
		httpx.Fail(w, err)
		return
	}
	audit(ctx, h.DB, "payroll.generate", "payroll", in.Month, map[string]any{"created": created, "refreshed": refreshed})
	httpx.JSON(w, http.StatusOK, map[string]int{"created": created, "refreshed": refreshed})
}

type lineIn struct {
	Bonus           int64  `json:"bonus"`
	Deductions      int64  `json:"deductions"`
	AdvanceRecovery int64  `json:"advance_recovery"`
	Note            string `json:"note"`
}

// UpdateLine edits bonus, deductions and advance recovery of a draft line.
func (h *Handler) UpdateLine(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in lineIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	const maxAmt = 100000000000
	if in.Bonus < 0 || in.Deductions < 0 || in.AdvanceRecovery < 0 || in.Bonus > maxAmt || in.Deductions > maxAmt || in.AdvanceRecovery > maxAmt {
		bad(w, "amounts cannot be negative")
		return
	}
	if len(in.Note) > 300 {
		bad(w, "note is too long (max 300 characters)")
		return
	}
	ctx := r.Context()
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(ctx)
	var status, emp string
	var basePay int64
	if err := tx.QueryRow(ctx, `SELECT status, employee_id::text, base_pay FROM hr.payroll_lines WHERE id=$1::bigint AND outlet_id=$2::bigint FOR UPDATE`,
		id, auth.OutletID(ctx)).Scan(&status, &emp, &basePay); err != nil {
		httpx.Fail(w, err)
		return
	}
	if status != "draft" {
		httpx.Error(w, http.StatusConflict, "this payslip is already paid and locked")
		return
	}
	var outstanding int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount-recovered),0)::bigint FROM hr.salary_advances WHERE employee_id=$1::bigint`, emp).Scan(&outstanding); err != nil {
		httpx.Fail(w, err)
		return
	}
	if in.AdvanceRecovery > outstanding {
		bad(w, "advance recovery is more than the outstanding advance")
		return
	}
	net := NetPay(basePay, in.Bonus, in.Deductions, in.AdvanceRecovery)
	if net < 0 {
		bad(w, "deductions and advance recovery are more than the pay")
		return
	}
	if _, err := tx.Exec(ctx, `UPDATE hr.payroll_lines SET bonus=$2, deductions=$3, advance_recovery=$4, net_pay=$5, note=NULLIF($6,'') WHERE id=$1::bigint`,
		id, in.Bonus, in.Deductions, in.AdvanceRecovery, net, in.Note); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		httpx.Fail(w, err)
		return
	}
	audit(ctx, h.DB, "payroll.update", "payroll_line", id, map[string]any{"bonus": in.Bonus, "deductions": in.Deductions, "advance_recovery": in.AdvanceRecovery, "net_pay": net})
	httpx.JSON(w, http.StatusOK, map[string]int64{"net_pay": net})
}

// DeleteLine removes a draft line (it can be generated again).
func (h *Handler) DeleteLine(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var status string
	err := h.DB.QueryRow(r.Context(), `SELECT status FROM hr.payroll_lines WHERE id=$1::bigint AND outlet_id=$2::bigint`, id, auth.OutletID(r.Context())).Scan(&status)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if status != "draft" {
		httpx.Error(w, http.StatusConflict, "this payslip is already paid and locked")
		return
	}
	if _, err := h.DB.Exec(r.Context(), `DELETE FROM hr.payroll_lines WHERE id=$1::bigint AND status='draft'`, id); err != nil {
		httpx.Fail(w, err)
		return
	}
	audit(r.Context(), h.DB, "payroll.delete", "payroll_line", id, nil)
	w.WriteHeader(http.StatusNoContent)
}

type payIn struct {
	PaidOn        string `json:"paid_on"`
	PaidVia       string `json:"paid_via"`
	CreateExpense *bool  `json:"create_expense"` // default true
}

// Pay locks the line, recovers advances and (optionally) books a Salary expense.
func (h *Handler) Pay(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in payIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.PaidVia = strings.ToLower(strings.TrimSpace(in.PaidVia))
	d, dok := parseDate(in.PaidOn)
	switch {
	case !dok:
		bad(w, "paid date must look like 2026-05-31")
		return
	case d.After(today()):
		bad(w, "paid date cannot be in the future")
		return
	case in.PaidVia != "cash" && in.PaidVia != "upi" && in.PaidVia != "bank":
		bad(w, "paid via must be cash, upi or bank")
		return
	}
	makeExpense := in.CreateExpense == nil || *in.CreateExpense

	ctx := r.Context()
	outlet := auth.OutletID(ctx)
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(ctx)

	var status, emp, name, month string
	var net, recovery int64
	if err := tx.QueryRow(ctx, `SELECT l.status, l.employee_id::text, e.name, to_char(l.month,'Mon YYYY'), l.net_pay, l.advance_recovery
		FROM hr.payroll_lines l JOIN hr.employees e ON e.id=l.employee_id
		WHERE l.id=$1::bigint AND l.outlet_id=$2::bigint FOR UPDATE OF l`, id, outlet).Scan(&status, &emp, &name, &month, &net, &recovery); err != nil {
		httpx.Fail(w, err)
		return
	}
	if status != "draft" {
		httpx.Error(w, http.StatusConflict, "this payslip is already paid")
		return
	}

	// recover advances, oldest first
	if recovery > 0 {
		rows, err := tx.Query(ctx, `SELECT id::text, amount-recovered FROM hr.salary_advances
			WHERE employee_id=$1::bigint AND amount>recovered ORDER BY advance_date, created_at FOR UPDATE`, emp)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		type adv struct {
			id   string
			left int64
		}
		var advs []adv
		for rows.Next() {
			var a adv
			if err := rows.Scan(&a.id, &a.left); err != nil {
				rows.Close()
				httpx.Fail(w, err)
				return
			}
			advs = append(advs, a)
		}
		rows.Close()
		need := recovery
		for _, a := range advs {
			if need == 0 {
				break
			}
			take := a.left
			if take > need {
				take = need
			}
			if _, err := tx.Exec(ctx, `UPDATE hr.salary_advances SET recovered=recovered+$2 WHERE id=$1::bigint`, a.id, take); err != nil {
				httpx.Fail(w, err)
				return
			}
			need -= take
		}
		if need > 0 {
			httpx.Error(w, http.StatusConflict, "the advance balance changed. Open the payslip and check the advance recovery")
			return
		}
	}

	var expenseID *string
	if makeExpense && net > 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO finance.expense_categories (outlet_id, name) VALUES ($1::bigint,'Salary') ON CONFLICT DO NOTHING`, outlet); err != nil {
			httpx.Fail(w, err)
			return
		}
		var eid string
		err := tx.QueryRow(ctx, `
			INSERT INTO finance.expenses (outlet_id, category_id, expense_date, amount, paid_via, note, created_by)
			SELECT $1::bigint, c.id, $2::date, $3, $4, $5, $6::bigint FROM finance.expense_categories c
			WHERE c.outlet_id=$1::bigint AND lower(c.name)='salary' RETURNING id::text`,
			outlet, in.PaidOn, net, in.PaidVia, "Salary "+month+" - "+name, auth.FromContext(ctx).Subject).Scan(&eid)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			httpx.Fail(w, err)
			return
		}
		if eid != "" {
			expenseID = &eid
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE hr.payroll_lines SET status='paid', paid_on=$2::date, paid_via=$3, expense_id=$4::bigint WHERE id=$1::bigint`,
		id, in.PaidOn, in.PaidVia, expenseID); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		httpx.Fail(w, err)
		return
	}
	audit(ctx, h.DB, "payroll.pay", "payroll_line", id, map[string]any{"net_pay": net, "advance_recovery": recovery, "paid_via": in.PaidVia, "expense": expenseID != nil})
	httpx.JSON(w, http.StatusOK, map[string]any{"status": "paid", "expense_id": expenseID})
}
