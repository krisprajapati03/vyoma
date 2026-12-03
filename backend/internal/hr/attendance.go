package hr

import (
	"net/http"
	"strings"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
)

func validStatus(s string) bool {
	return s == "present" || s == "absent" || s == "half_day" || s == "leave"
}

// checkDate validates an attendance date: a real date, not in the future.
func checkDate(w http.ResponseWriter, s string) bool {
	d, ok := parseDate(s)
	if !ok {
		bad(w, "date must look like 2026-05-31")
		return false
	}
	if d.After(today()) {
		bad(w, "attendance cannot be marked for a future date")
		return false
	}
	return true
}

type sheetRow struct {
	EmployeeID  string `json:"employee_id"`
	Name        string `json:"name"`
	Designation string `json:"designation"`
	Status      string `json:"status"` // empty = not marked
	CheckIn     string `json:"check_in"`
	CheckOut    string `json:"check_out"`
	Note        string `json:"note"`
}

// DaySheet lists every active employee with their mark for one date.
func (h *Handler) DaySheet(w http.ResponseWriter, r *http.Request) {
	date := r.URL.Query().Get("date")
	if date == "" {
		date = today().Format("2006-01-02")
	}
	if _, ok := parseDate(date); !ok {
		bad(w, "date must look like 2026-05-31")
		return
	}
	rows, err := h.DB.Query(r.Context(), `
		SELECT e.id::text, e.name, COALESCE(e.designation,''), COALESCE(a.status,''),
		       COALESCE(to_char(a.check_in,'HH24:MI'),''), COALESCE(to_char(a.check_out,'HH24:MI'),''), COALESCE(a.note,'')
		FROM hr.employees e LEFT JOIN hr.attendance a ON a.employee_id=e.id AND a.att_date=$2::date
		WHERE e.outlet_id=$1::bigint AND (e.is_active OR a.id IS NOT NULL)
		ORDER BY lower(e.name)`, auth.OutletID(r.Context()), date)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	items := []sheetRow{}
	for rows.Next() {
		var s sheetRow
		if err := rows.Scan(&s.EmployeeID, &s.Name, &s.Designation, &s.Status, &s.CheckIn, &s.CheckOut, &s.Note); err != nil {
			httpx.Fail(w, err)
			return
		}
		items = append(items, s)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"date": date, "items": items})
}

type markIn struct {
	EmployeeID string `json:"employee_id"`
	Date       string `json:"date"`
	Status     string `json:"status"`
	CheckIn    string `json:"check_in"`
	CheckOut   string `json:"check_out"`
	Note       string `json:"note"`
}

// Mark sets (or changes) one employee's attendance for one date.
func (h *Handler) Mark(w http.ResponseWriter, r *http.Request) {
	var in markIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	switch {
	case !httpx.IsID(in.EmployeeID):
		bad(w, "choose an employee")
		return
	case !validStatus(in.Status):
		bad(w, "status must be present, absent, half_day or leave")
		return
	case in.CheckIn != "" && !timeRe.MatchString(in.CheckIn), in.CheckOut != "" && !timeRe.MatchString(in.CheckOut):
		bad(w, "time must look like 09:30")
		return
	case in.CheckIn != "" && in.CheckOut != "" && in.CheckOut < in.CheckIn:
		bad(w, "check-out is before check-in")
		return
	case len(in.Note) > 300:
		bad(w, "note is too long (max 300 characters)")
		return
	}
	if !checkDate(w, in.Date) {
		return
	}
	if !h.employeeExists(r.Context(), in.EmployeeID) {
		bad(w, "this employee does not exist")
		return
	}
	_, err := h.DB.Exec(r.Context(), `
		INSERT INTO hr.attendance (outlet_id, employee_id, att_date, status, check_in, check_out, note, marked_by)
		VALUES ($1::bigint,$2::bigint,$3::date,$4,NULLIF($5,'')::time,NULLIF($6,'')::time,NULLIF($7,''),$8::bigint)
		ON CONFLICT (employee_id, att_date) DO UPDATE SET status=EXCLUDED.status, check_in=EXCLUDED.check_in,
		  check_out=EXCLUDED.check_out, note=EXCLUDED.note, marked_by=EXCLUDED.marked_by`,
		auth.OutletID(r.Context()), in.EmployeeID, in.Date, in.Status, in.CheckIn, in.CheckOut, in.Note,
		auth.FromContext(r.Context()).Subject)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	audit(r.Context(), h.DB, "attendance.mark", "employee", in.EmployeeID, map[string]any{"date": in.Date, "status": in.Status})
	w.WriteHeader(http.StatusNoContent)
}

type bulkIn struct {
	Date        string   `json:"date"`
	Status      string   `json:"status"`
	EmployeeIDs []string `json:"employee_ids"` // empty = every active employee
	Overwrite   bool     `json:"overwrite"`    // false = only employees not yet marked
}

// MarkBulk marks many employees in one tap (for example "all present").
func (h *Handler) MarkBulk(w http.ResponseWriter, r *http.Request) {
	var in bulkIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	if !validStatus(in.Status) {
		bad(w, "status must be present, absent, half_day or leave")
		return
	}
	if !checkDate(w, in.Date) {
		return
	}
	for _, id := range in.EmployeeIDs {
		if !httpx.IsID(id) {
			bad(w, "invalid employee id")
			return
		}
	}
	conflict := "DO NOTHING"
	if in.Overwrite {
		conflict = "DO UPDATE SET status=EXCLUDED.status, marked_by=EXCLUDED.marked_by"
	}
	tag, err := h.DB.Exec(r.Context(), `
		INSERT INTO hr.attendance (outlet_id, employee_id, att_date, status, marked_by)
		SELECT e.outlet_id, e.id, $2::date, $3, $4::bigint FROM hr.employees e
		WHERE e.outlet_id=$1::bigint AND e.is_active AND (cardinality($5::text[])=0 OR e.id::text = ANY($5::text[]))
		ON CONFLICT (employee_id, att_date) `+conflict,
		auth.OutletID(r.Context()), in.Date, in.Status, auth.FromContext(r.Context()).Subject, in.EmployeeIDs)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	audit(r.Context(), h.DB, "attendance.bulk", "attendance", in.Date, map[string]any{"status": in.Status, "count": tag.RowsAffected(), "overwrite": in.Overwrite})
	httpx.JSON(w, http.StatusOK, map[string]int64{"marked": tag.RowsAffected()})
}

// ClearMark removes one mark (back to "not marked").
func (h *Handler) ClearMark(w http.ResponseWriter, r *http.Request) {
	emp, date := r.URL.Query().Get("employee_id"), r.URL.Query().Get("date")
	if !httpx.IsID(emp) {
		bad(w, "choose an employee")
		return
	}
	if !checkDate(w, date) {
		return
	}
	if _, err := h.DB.Exec(r.Context(), `DELETE FROM hr.attendance WHERE employee_id=$1::bigint AND att_date=$2::date AND outlet_id=$3::bigint`,
		emp, date, auth.OutletID(r.Context())); err != nil {
		httpx.Fail(w, err)
		return
	}
	audit(r.Context(), h.DB, "attendance.clear", "employee", emp, map[string]any{"date": date})
	w.WriteHeader(http.StatusNoContent)
}

type monthRow struct {
	EmployeeID  string   `json:"employee_id"`
	Name        string   `json:"name"`
	Designation string   `json:"designation"`
	Days        []string `json:"days"` // one entry per day, empty = not marked
	Present     int      `json:"present"`
	Absent      int      `json:"absent"`
	HalfDay     int      `json:"half_day"`
	Leave       int      `json:"leave"`
}

// MonthGrid returns every employee with a status per day for ?month=YYYY-MM.
func (h *Handler) MonthGrid(w http.ResponseWriter, r *http.Request) {
	ms := r.URL.Query().Get("month")
	if ms == "" {
		ms = today().Format("2006-01")
	}
	m, ok := parseMonth(ms)
	if !ok {
		bad(w, "month must look like 2026-05")
		return
	}
	dim := daysIn(m)
	outlet := auth.OutletID(r.Context())
	rows, err := h.DB.Query(r.Context(), `
		SELECT e.id::text, e.name, COALESCE(e.designation,''), a.att_date, a.status
		FROM hr.employees e
		LEFT JOIN hr.attendance a ON a.employee_id=e.id AND a.att_date >= $2::date AND a.att_date < ($2::date + interval '1 month')
		WHERE e.outlet_id=$1::bigint
		  AND (e.is_active OR a.id IS NOT NULL)
		ORDER BY lower(e.name), e.id`, outlet, m.Format("2006-01-02"))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	list := []*monthRow{}
	idx := map[string]*monthRow{}
	for rows.Next() {
		var id, name, desig string
		var d *time.Time
		var st *string
		if err := rows.Scan(&id, &name, &desig, &d, &st); err != nil {
			httpx.Fail(w, err)
			return
		}
		mr := idx[id]
		if mr == nil {
			mr = &monthRow{EmployeeID: id, Name: name, Designation: desig, Days: make([]string, dim)}
			idx[id] = mr
			list = append(list, mr)
		}
		if d != nil && st != nil {
			mr.Days[d.Day()-1] = *st
			switch *st {
			case "present":
				mr.Present++
			case "absent":
				mr.Absent++
			case "half_day":
				mr.HalfDay++
			case "leave":
				mr.Leave++
			}
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"month": ms, "days_in_month": dim, "employees": list})
}
