// Package hr manages employees, attendance, salary advances and payroll for one outlet.
//
//	employees, attendance          permission hr.manage     (owner + manager)
//	advances, payroll, payslips    permission salary.manage (owner only)
package hr

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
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

// parseMonth reads "2026-05" and returns the first day of that month.
func parseMonth(s string) (time.Time, bool) {
	t, err := time.Parse("2006-01", s)
	return t, err == nil
}

func daysIn(month time.Time) int {
	return month.AddDate(0, 1, -1).Day()
}

var phoneRe = regexp.MustCompile(`^[0-9+\-\s]{7,15}$`)

var timeRe = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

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

func bad(w http.ResponseWriter, msg string) { httpx.Error(w, http.StatusBadRequest, msg) }

// employeeExists checks the employee belongs to the caller's outlet.
func (h *Handler) employeeExists(ctx context.Context, id string) bool {
	var n int
	err := h.DB.QueryRow(ctx, `SELECT count(*) FROM hr.employees WHERE id=$1::bigint AND outlet_id=$2::bigint`, id, auth.OutletID(ctx)).Scan(&n)
	return err == nil && n > 0
}
