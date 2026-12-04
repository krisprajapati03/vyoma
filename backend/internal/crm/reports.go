package crm

import (
	"net/http"
	"time"

	"github.com/crew/online-pos/backend/internal/httpx"
)

// Sales reports. A super admin sees everybody; everyone else with reports.view sees only their own numbers
// (agent report) or their own leads (call attempts). The lead-source report is company-wide.

// reportRange reads from / to (YYYY-MM-DD, India time, both days included). Default: the last 30 days.
func reportRange(r *http.Request) (from, to time.Time, msg string) {
	today := time.Now().In(ist)
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, ist)
	from, to = today.AddDate(0, 0, -29), today.AddDate(0, 0, 1)
	var err error
	if v := r.URL.Query().Get("from"); v != "" {
		if from, err = time.ParseInLocation("2006-01-02", v, ist); err != nil {
			return from, to, "from must be a date like 2026-12-01"
		}
	}
	if v := r.URL.Query().Get("to"); v != "" {
		var t time.Time
		if t, err = time.ParseInLocation("2006-01-02", v, ist); err != nil {
			return from, to, "to must be a date like 2026-12-31"
		}
		to = t.AddDate(0, 0, 1)
	}
	if !to.After(from) {
		return from, to, "the end date must not be before the start date"
	}
	if to.Sub(from) > 366*24*time.Hour {
		return from, to, "choose a range of at most one year"
	}
	return from, to, ""
}

// scope returns "" (everybody) or the user id the report is limited to.
func scope(r *http.Request) string {
	a := actorOf(r)
	if Can(a.Role, "reports.all") {
		return ""
	}
	return a.ID
}

// AgentReport: per sales person - calls, talk time, follow-ups, demos booked, leads received, trials started, paid.
func (h *Handler) AgentReport(w http.ResponseWriter, r *http.Request) {
	from, to, msg := reportRange(r)
	if msg != "" {
		bad(w, msg)
		return
	}
	rows, err := h.DB.Query(r.Context(), `
		SELECT u.id::text, u.name, u.role,
		  (SELECT count(*) FROM crm.leads l WHERE l.owner_id=u.id AND l.deleted_at IS NULL),
		  (SELECT count(*) FROM crm.lead_owner_history h WHERE h.to_user=u.id AND h.created_at>=$1 AND h.created_at<$2),
		  (SELECT count(*) FROM crm.lead_activities a WHERE a.user_id=u.id AND a.kind='call' AND a.created_at>=$1 AND a.created_at<$2),
		  (SELECT count(*) FROM crm.lead_activities a WHERE a.user_id=u.id AND a.kind='call' AND a.created_at>=$1 AND a.created_at<$2
		       AND a.outcome IN ('connected','interested','callback','demo_booked','not_interested')),
		  (SELECT COALESCE(sum(a.duration_sec),0)/60 FROM crm.lead_activities a WHERE a.user_id=u.id AND a.created_at>=$1 AND a.created_at<$2),
		  (SELECT count(*) FROM crm.lead_activities a WHERE a.user_id=u.id AND a.kind='follow_up' AND a.created_at>=$1 AND a.created_at<$2),
		  (SELECT count(*) FROM crm.lead_activities a WHERE a.user_id=u.id AND a.outcome='demo_booked' AND a.created_at>=$1 AND a.created_at<$2),
		  (SELECT count(*) FROM core.brands b JOIN crm.leads l ON l.id=b.lead_id
		     WHERE l.owner_id=u.id AND b.created_at>=$1 AND b.created_at<$2),
		  (SELECT count(*) FROM core.brands b JOIN crm.leads l ON l.id=b.lead_id
		     WHERE l.owner_id=u.id AND b.created_at>=$1 AND b.created_at<$2 AND l.stage='paid')
		FROM crm.users u
		WHERE u.is_active AND u.role IN ('sales','super_admin') AND ($3='' OR u.id=$3::bigint)
		ORDER BY u.name`, from, to, scope(r))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	type row struct {
		UserID      string `json:"user_id"`
		Name        string `json:"name"`
		Role        string `json:"role"`
		OwnedLeads  int    `json:"owned_leads"`
		Received    int    `json:"leads_received"`
		Calls       int    `json:"calls"`
		Connected   int    `json:"connected_calls"`
		TalkMinutes int    `json:"talk_minutes"`
		FollowUps   int    `json:"follow_ups"`
		DemosBooked int    `json:"demos_booked"`
		Trials      int    `json:"trials_started"`
		Paid        int    `json:"paid"`
	}
	out := []row{}
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.UserID, &x.Name, &x.Role, &x.OwnedLeads, &x.Received, &x.Calls, &x.Connected, &x.TalkMinutes,
			&x.FollowUps, &x.DemosBooked, &x.Trials, &x.Paid); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, x)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"from": from.Format("2006-01-02"), "to": to.AddDate(0, 0, -1).Format("2006-01-02"), "agents": out})
}

// SourceReport: leads created in the range per source, and how far they got. Optional filters: utm_source, utm_campaign.
func (h *Handler) SourceReport(w http.ResponseWriter, r *http.Request) {
	from, to, msg := reportRange(r)
	if msg != "" {
		bad(w, msg)
		return
	}
	q := r.URL.Query()
	utmSource, utmCampaign := clean(q.Get("utm_source")), clean(q.Get("utm_campaign"))
	rows, err := h.DB.Query(r.Context(), `
		SELECT l.source, count(*),
		  count(*) FILTER (WHERE EXISTS (SELECT 1 FROM crm.lead_activities a WHERE a.lead_id=l.id AND a.kind='call')),
		  count(*) FILTER (WHERE l.stage IN ('demo','demo_done') OR EXISTS (SELECT 1 FROM crm.lead_activities a WHERE a.lead_id=l.id AND a.kind='demo')),
		  count(*) FILTER (WHERE EXISTS (SELECT 1 FROM core.brands b WHERE b.lead_id=l.id)),
		  count(*) FILTER (WHERE l.stage IN ('paid','not_renewed')),
		  count(*) FILTER (WHERE l.stage='lost'),
		  count(*) FILTER (WHERE l.is_hot)
		FROM crm.leads l
		WHERE l.deleted_at IS NULL AND l.created_at>=$1 AND l.created_at<$2
		  AND ($3='' OR l.utm_source=$3) AND ($4='' OR l.utm_campaign=$4)
		GROUP BY l.source ORDER BY count(*) DESC, l.source`, from, to, utmSource, utmCampaign)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	type row struct {
		Source    string `json:"source"`
		Leads     int    `json:"leads"`
		Contacted int    `json:"contacted"`
		Demos     int    `json:"demos"`
		Trials    int    `json:"trials"`
		Paid      int    `json:"paid"`
		Lost      int    `json:"lost"`
		Hot       int    `json:"hot"`
	}
	out := []row{}
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.Source, &x.Leads, &x.Contacted, &x.Demos, &x.Trials, &x.Paid, &x.Lost, &x.Hot); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, x)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"from": from.Format("2006-01-02"), "to": to.AddDate(0, 0, -1).Format("2006-01-02"), "sources": out})
}

// CallAttemptsReport: how many open leads had 0, 1, 2, 3, 4 and 5+ call attempts. With ?bucket=N it also lists the
// leads of that bucket (up to 200), so the team can go and call the ones nobody has tried.
func (h *Handler) CallAttemptsReport(w http.ResponseWriter, r *http.Request) {
	bucket := -1
	if v := r.URL.Query().Get("bucket"); v != "" {
		if len(v) != 1 || v[0] < '0' || v[0] > '5' {
			bad(w, "bucket must be 0 to 5 (5 means 5 or more)")
			return
		}
		bucket = int(v[0] - '0')
	}
	const open = `
		WITH c AS (
			SELECT l.id, l.business_name, l.contact_name, l.phone, l.stage, COALESCE(u.name,'') AS owner,
			       LEAST((SELECT count(*) FROM crm.lead_activities a WHERE a.lead_id=l.id AND a.kind='call'), 5)::int AS n
			FROM crm.leads l LEFT JOIN crm.users u ON u.id=l.owner_id
			WHERE l.deleted_at IS NULL AND l.stage IN ('new','contacted','demo','demo_done') AND ($1='' OR l.owner_id=$1::bigint)
		)`
	rows, err := h.DB.Query(r.Context(), open+` SELECT n, count(*) FROM c GROUP BY n`, scope(r))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	counts := make([]int, 6)
	for rows.Next() {
		var n, k int
		if err := rows.Scan(&n, &k); err != nil {
			rows.Close()
			httpx.Fail(w, err)
			return
		}
		counts[n] = k
	}
	rows.Close()

	type lrow struct {
		ID           string `json:"id"`
		BusinessName string `json:"business_name"`
		ContactName  string `json:"contact_name"`
		Phone        string `json:"phone"`
		Stage        string `json:"stage"`
		Owner        string `json:"owner"`
	}
	leads := []lrow{}
	if bucket >= 0 {
		lr, err := h.DB.Query(r.Context(), open+` SELECT id::text, business_name, contact_name, phone, stage, owner FROM c WHERE n=$2 ORDER BY id DESC LIMIT 200`, scope(r), bucket)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		defer lr.Close()
		for lr.Next() {
			var x lrow
			if err := lr.Scan(&x.ID, &x.BusinessName, &x.ContactName, &x.Phone, &x.Stage, &x.Owner); err != nil {
				httpx.Fail(w, err)
				return
			}
			leads = append(leads, x)
		}
	}
	type b struct {
		Attempts int `json:"attempts"`
		Leads    int `json:"leads"`
	}
	buckets := make([]b, 6)
	for i := range buckets {
		buckets[i] = b{i, counts[i]}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"buckets": buckets, "leads": leads})
}
