// Package reports holds the read-only reporting endpoints (permission report.view, one outlet each).
// Sales always means bills with status='paid', grouped by the Indian business day of bills.paid_at.
package reports

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Handler struct{ DB *pgxpool.Pool }

func New(db *pgxpool.Pool) *Handler { return &Handler{DB: db} }

// ist is the business time zone (fixed offset, no tz database needed).
var ist = time.FixedZone("IST", 5*3600+1800)

const (
	dateLayout = "2006-01-02"
	maxDays    = 366
)

// billWhere selects paid bills of one outlet ($1) whose paid_at falls on IST days $2..$3 (inclusive). Alias: b.
// A deleted bill (bill_resequencing feature) is excluded: once deleted it must stop counting toward sales,
// tax or cash figures, even though the row itself is kept forever for audit.
const billWhere = ` b.outlet_id = $1::bigint AND b.status = 'paid' AND b.deleted_at IS NULL
	AND b.paid_at >= (($2::date)::timestamp AT TIME ZONE 'Asia/Kolkata')
	AND b.paid_at <  ((($3::date) + 1)::timestamp AT TIME ZONE 'Asia/Kolkata') `

func todayIST() time.Time {
	n := time.Now().In(ist)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// dateRange is an inclusive IST day range.
type dateRange struct {
	From, To time.Time
}

func (d dateRange) FromS() string { return d.From.Format(dateLayout) }
func (d dateRange) ToS() string   { return d.To.Format(dateLayout) }
func (d dateRange) Days() int     { return int(d.To.Sub(d.From).Hours()/24) + 1 }

// previous is the period of the same length that ends the day before From.
func (d dateRange) previous() dateRange {
	n := d.Days()
	return dateRange{From: d.From.AddDate(0, 0, -n), To: d.From.AddDate(0, 0, -1)}
}

func parseDay(s string) (time.Time, bool) {
	t, err := time.Parse(dateLayout, s)
	return t, err == nil
}

// parseRange reads ?from=YYYY-MM-DD&to=YYYY-MM-DD. Missing "to" = today, missing "from" = "to".
func parseRange(w http.ResponseWriter, r *http.Request) (dateRange, bool) {
	q := r.URL.Query()
	to, from := todayIST(), time.Time{}
	if s := q.Get("to"); s != "" {
		t, ok := parseDay(s)
		if !ok {
			httpx.Error(w, http.StatusBadRequest, "'to' must be a date like 2026-04-30")
			return dateRange{}, false
		}
		to = t
	}
	from = to
	if s := q.Get("from"); s != "" {
		t, ok := parseDay(s)
		if !ok {
			httpx.Error(w, http.StatusBadRequest, "'from' must be a date like 2026-04-01")
			return dateRange{}, false
		}
		from = t
	}
	if from.After(to) {
		httpx.Error(w, http.StatusBadRequest, "'from' date must not be after 'to' date")
		return dateRange{}, false
	}
	d := dateRange{From: from, To: to}
	if d.Days() > maxDays {
		httpx.Error(w, http.StatusBadRequest, fmt.Sprintf("date range is too long (maximum %d days)", maxDays))
		return dateRange{}, false
	}
	return d, true
}

// ---------- output: JSON, or CSV download with ?format=csv ----------

type csvTable struct {
	Header []string
	Rows   [][]string
}

func wantsCSV(r *http.Request) bool { return r.URL.Query().Get("format") == "csv" }

// reply sends JSON, or the CSV table as an attachment when ?format=csv. table is only built for CSV.
func reply(w http.ResponseWriter, r *http.Request, name string, d dateRange, body any, table func() csvTable) {
	if !wantsCSV(r) {
		if f := r.URL.Query().Get("format"); f != "" && f != "json" {
			httpx.Error(w, http.StatusBadRequest, "format must be json or csv")
			return
		}
		httpx.JSON(w, http.StatusOK, body)
		return
	}
	t := table()
	fn := fmt.Sprintf("%s_%s_to_%s.csv", name, d.FromS(), d.ToS())
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+fn+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte("\xef\xbb\xbf")) // BOM so Excel reads UTF-8
	cw := csv.NewWriter(w)
	_ = cw.Write(t.Header)
	_ = cw.WriteAll(t.Rows)
	cw.Flush()
}

// txt neutralises spreadsheet formulas in user-typed text (names, notes).
func txt(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// rs formats paise as rupees with two decimals for CSV ("1234.50").
func rs(p int64) string {
	sign := ""
	if p < 0 {
		sign, p = "-", -p
	}
	return fmt.Sprintf("%s%d.%02d", sign, p/100, p%100)
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// pct returns a percentage change, nil when there is nothing to compare with.
func pctChange(cur, prev int64) *float64 {
	if prev == 0 {
		return nil
	}
	v := float64(cur-prev) * 100 / float64(prev)
	v = float64(int64(v*100+sign(v)*0.5)) / 100
	return &v
}

func sign(v float64) float64 {
	if v < 0 {
		return -1
	}
	return 1
}

func share(part, total int64) float64 {
	if total == 0 {
		return 0
	}
	return float64(int64(float64(part)*10000/float64(total)+0.5)) / 100
}

func avg(sum, n int64) int64 {
	if n == 0 {
		return 0
	}
	return (sum + n/2) / n
}

func ftoa(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func hourLabel(h int) string { return fmt.Sprintf("%02d:00-%02d:59", h, h) }
