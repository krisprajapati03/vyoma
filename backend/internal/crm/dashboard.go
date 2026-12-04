package crm

import (
	"net/http"
	"time"

	"github.com/crew/online-pos/backend/internal/httpx"
)

type expiring struct {
	BrandID  string    `json:"brand_id"`
	Brand    string    `json:"brand"`
	Plan     string    `json:"plan"`
	Status   string    `json:"status"`
	EndsAt   time.Time `json:"ends_at"`
	DaysLeft int       `json:"days_left"`
}

// Dashboard returns only the sections the caller's role may see.
func (h *Handler) Dashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	role := actorOf(r).Role
	out := map[string]any{}

	if Can(role, "leads.view") {
		stages := map[string]int{}
		for _, s := range leadStages {
			stages[s] = 0
		}
		rows, err := h.DB.Query(ctx, `SELECT stage, count(*) FROM crm.leads WHERE deleted_at IS NULL GROUP BY stage`)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		for rows.Next() {
			var s string
			var n int
			if err := rows.Scan(&s, &n); err != nil {
				rows.Close()
				httpx.Fail(w, err)
				return
			}
			stages[s] = n
		}
		rows.Close()
		out["leads_by_stage"] = stages
	}

	if Can(role, "brands.view") || Can(role, "subscriptions.view") {
		var brands, activeBrands, outlets, activeOutlets int
		err := h.DB.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM core.brands), (SELECT count(*) FROM core.brands WHERE is_active),
			       (SELECT count(*) FROM core.outlets WHERE status<>'closed'), (SELECT count(*) FROM core.outlets WHERE status IN ('active','trial'))`).
			Scan(&brands, &activeBrands, &outlets, &activeOutlets)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		out["brands"] = map[string]int{"total": brands, "active": activeBrands}
		out["outlets"] = map[string]int{"total": outlets, "live": activeOutlets}
	}

	if Can(role, "subscriptions.view") {
		subs := map[string]int{"trial": 0, "active": 0, "expired": 0, "cancelled": 0, "none": 0}
		var mrr int64
		rows, err := h.DB.Query(ctx, `
			SELECT COALESCE(cs.eff,'none') AS st, count(*),
			       COALESCE(SUM(CASE WHEN cs.eff='active' THEN
			           CASE WHEN cs.billing_cycle='yearly' THEN round(cs.price_yearly/12.0) ELSE cs.price_monthly END END),0)::bigint
			FROM core.brands b `+curSub+` GROUP BY st`)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		for rows.Next() {
			var s string
			var n int
			var m int64
			if err := rows.Scan(&s, &n, &m); err != nil {
				rows.Close()
				httpx.Fail(w, err)
				return
			}
			if s == "past_due" {
				s = "expired"
			}
			subs[s] += n
			mrr += m
		}
		rows.Close()
		out["subscriptions"] = subs
		out["mrr"] = mrr

		list := []expiring{}
		rows, err = h.DB.Query(ctx, `
			SELECT b.id::text, b.name, cs.plan_name, cs.eff, cs.ends_at
			FROM core.brands b `+curSub+`
			WHERE cs.eff IN ('trial','active') AND cs.ends_at BETWEEN now() AND now() + interval '14 days'
			ORDER BY cs.ends_at LIMIT 50`)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		for rows.Next() {
			var e expiring
			if err := rows.Scan(&e.BrandID, &e.Brand, &e.Plan, &e.Status, &e.EndsAt); err != nil {
				rows.Close()
				httpx.Fail(w, err)
				return
			}
			e.DaysLeft = int(time.Until(e.EndsAt).Hours()/24 + 0.999)
			list = append(list, e)
		}
		rows.Close()
		out["expiring_soon"] = list
	}

	if Can(role, "tickets.view") {
		var open, progress, urgent int
		err := h.DB.QueryRow(ctx, `
			SELECT count(*) FILTER (WHERE status='open'), count(*) FILTER (WHERE status='in_progress'),
			       count(*) FILTER (WHERE status IN ('open','in_progress') AND priority IN ('high','urgent'))
			FROM crm.tickets`).Scan(&open, &progress, &urgent)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		out["tickets"] = map[string]int{"open": open, "in_progress": progress, "high_priority": urgent}
	}

	if Can(role, "invoices.view") {
		var unpaid int
		var due int64
		err := h.DB.QueryRow(ctx, `
			SELECT count(*), COALESCE(SUM(i.total - COALESCE((SELECT SUM(amount) FROM crm.payments p WHERE p.invoice_id=i.id),0)),0)::bigint
			FROM crm.invoices i WHERE i.status='unpaid'`).Scan(&unpaid, &due)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		out["invoices"] = map[string]any{"unpaid": unpaid, "amount_due": due}
	}

	if err := h.dashboardExtras(ctx, role, out); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
