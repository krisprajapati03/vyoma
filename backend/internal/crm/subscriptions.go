package crm

import (
	"net/http"
	"time"

	"github.com/crew/online-pos/backend/internal/httpx"
)

// ---------------- list (current subscription of every brand) ----------------

type subListRow struct {
	BrandID      string     `json:"brand_id"`
	Brand        string     `json:"brand"`
	BrandActive  bool       `json:"brand_active"`
	SubID        *string    `json:"subscription_id"`
	Plan         string     `json:"plan"`
	Status       string     `json:"status"`
	BillingCycle string     `json:"billing_cycle"`
	EndsAt       *time.Time `json:"ends_at"`
	DaysLeft     *int       `json:"days_left"`
	Price        int64      `json:"price"`
	ExtraUsers   int        `json:"extra_users"`
}

func (h *Handler) ListSubscriptions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	search, status := clean(q.Get("q")), q.Get("status")
	expiring := atoi(q.Get("expiring_days"))
	limit, offset := pageParams(r, 200, 500)
	rows, err := h.DB.Query(r.Context(), `
		SELECT b.id::text, b.name, b.is_active, cs.id::text, COALESCE(cs.plan_name,''), COALESCE(cs.eff,'none'), COALESCE(cs.billing_cycle,''), cs.ends_at,
		       CASE WHEN cs.billing_cycle='yearly' THEN COALESCE(cs.price_yearly,0) ELSE COALESCE(cs.price_monthly,0) END, COALESCE(cs.extra_users,0)
		FROM core.brands b `+curSub+`
		WHERE ($1='' OR b.name ILIKE $1 OR b.owner_name ILIKE $1)
		  AND ($2='' OR COALESCE(cs.eff,'none')=$2)
		  AND ($3=0 OR (cs.eff IN ('trial','active') AND cs.ends_at BETWEEN now() AND now() + make_interval(days => $3)))
		ORDER BY cs.ends_at NULLS FIRST, b.name LIMIT $4 OFFSET $5`, likeOrEmpty(search), status, expiring, limit, offset)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []subListRow{}
	for rows.Next() {
		var s subListRow
		if err := rows.Scan(&s.BrandID, &s.Brand, &s.BrandActive, &s.SubID, &s.Plan, &s.Status, &s.BillingCycle, &s.EndsAt, &s.Price, &s.ExtraUsers); err != nil {
			httpx.Fail(w, err)
			return
		}
		if s.EndsAt != nil {
			d := int(time.Until(*s.EndsAt).Hours() / 24)
			if time.Until(*s.EndsAt) > 0 {
				d = int(time.Until(*s.EndsAt).Hours()/24 + 0.999)
			}
			s.DaysLeft = &d
		}
		out = append(out, s)
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) BrandSubscriptions(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	rows, err := h.DB.Query(r.Context(), subSelect+` WHERE s.brand_id=$1::bigint ORDER BY s.created_at DESC`, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []subRow{}
	for rows.Next() {
		s, err := scanSub(rows)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, s)
	}
	httpx.JSON(w, http.StatusOK, out)
}

// ---------------- helpers ----------------

// planFits checks that the brand's current outlets and users fit inside the plan. Returns a reason or "".
func planFits(r *http.Request, q querier, brandID, planID string, extraUsers int) (string, error) {
	var name string
	var maxO, maxU, outlets, users int
	err := q.QueryRow(r.Context(), `
		SELECT p.name, p.max_outlets, p.max_users,
		       (SELECT count(*) FROM core.outlets o WHERE o.brand_id=$1::bigint AND o.status<>'closed'),
		       (SELECT count(*) FROM core.users u WHERE u.brand_id=$1::bigint AND u.is_active)
		FROM crm.plans p WHERE p.id=$2::bigint`, brandID, planID).Scan(&name, &maxO, &maxU, &outlets, &users)
	if err != nil {
		return "", err
	}
	if outlets > maxO {
		return "the " + name + " plan allows " + itoa(maxO) + " outlet(s) but this restaurant has " + itoa(outlets) + ". Close an outlet or pick a bigger plan.", nil
	}
	if users > maxU+extraUsers {
		return "the " + name + " plan allows " + itoa(maxU+extraUsers) + " users but this restaurant has " + itoa(users) + " active users. Pick a bigger plan.", nil
	}
	return "", nil
}

// ---------------- assign a plan to a brand ----------------

type assignIn struct {
	PlanID       string `json:"plan_id"`
	BillingCycle string `json:"billing_cycle"`
	Status       string `json:"status"` // trial | active
	TrialDays    int    `json:"trial_days"`
	Invoice      bool   `json:"invoice"`
}

func (h *Handler) AssignSubscription(w http.ResponseWriter, r *http.Request) {
	brandID, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in assignIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Status == "" {
		in.Status = "trial"
	}
	if in.BillingCycle == "" {
		in.BillingCycle = "monthly"
	}
	if in.TrialDays == 0 {
		in.TrialDays = 14
	}
	switch {
	case !httpx.IsID(in.PlanID):
		bad(w, "choose a plan")
		return
	case !oneOf(in.Status, "trial", "active"):
		bad(w, "status must be trial or active")
		return
	case !oneOf(in.BillingCycle, "monthly", "yearly"):
		bad(w, "billing cycle must be monthly or yearly")
		return
	case in.Status == "trial" && (in.TrialDays < 1 || in.TrialDays > 90):
		bad(w, "trial days must be between 1 and 90")
		return
	}
	// sales may only start trials; paid subscriptions need subscriptions.write
	if in.Status == "active" && !Can(actorOf(r).Role, "subscriptions.write") {
		httpx.Error(w, http.StatusForbidden, "you do not have permission")
		return
	}
	if in.Invoice && !Can(actorOf(r).Role, "invoices.write") {
		httpx.Error(w, http.StatusForbidden, "you do not have permission to create invoices")
		return
	}
	ctx := r.Context()
	var planName string
	var active bool
	var pm, py int64
	if err := h.DB.QueryRow(ctx, `SELECT name, is_active, price_monthly, price_yearly FROM crm.plans WHERE id=$1::bigint`, in.PlanID).Scan(&planName, &active, &pm, &py); err != nil {
		bad(w, "the chosen plan does not exist")
		return
	}
	if !active {
		bad(w, "the chosen plan is not active")
		return
	}
	actor := actorOf(r).ID
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(ctx)
	var lock int
	if err := tx.QueryRow(ctx, `SELECT 1 FROM core.brands WHERE id=$1::bigint FOR UPDATE`, brandID).Scan(&lock); err != nil {
		httpx.Fail(w, err)
		return
	}
	if msg, err := planFits(r, tx, brandID, in.PlanID, 0); err != nil {
		httpx.Fail(w, err)
		return
	} else if msg != "" {
		conflict(w, msg)
		return
	}
	if in.Status == "trial" {
		var paying bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM crm.subscriptions WHERE brand_id=$1::bigint AND status='active' AND ends_at > now())`, brandID).Scan(&paying); err != nil {
			httpx.Fail(w, err)
			return
		}
		if paying {
			conflict(w, "this restaurant already has an active paid subscription; use change plan instead")
			return
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE crm.subscriptions SET status='cancelled', ends_at=LEAST(ends_at, now()) WHERE brand_id=$1::bigint AND status<>'cancelled'`, brandID); err != nil {
		httpx.Fail(w, err)
		return
	}
	now := time.Now()
	ends := now.Add(time.Duration(in.TrialDays) * 24 * time.Hour)
	if in.Status == "active" {
		ends = addCycle(now, in.BillingCycle)
	}
	var subID string
	if err := tx.QueryRow(ctx, `
		INSERT INTO crm.subscriptions (brand_id, plan_id, status, billing_cycle, starts_at, ends_at, created_by)
		VALUES ($1::bigint,$2::bigint,$3,$4,$5,$6,$7::bigint) RETURNING id::text`,
		brandID, in.PlanID, in.Status, in.BillingCycle, now, ends, actor).Scan(&subID); err != nil {
		httpx.Fail(w, err)
		return
	}
	var invoiceID string
	if in.Status == "active" {
		syncLeadStage(r, tx, brandID)
		if in.Invoice {
			price := pm
			if in.BillingCycle == "yearly" {
				price = py
			}
			invoiceID, _, err = createInvoice(r, tx, actor, brandID, subID, planName+" plan, "+in.BillingCycle+" subscription", price, true)
			if err != nil {
				httpx.Fail(w, err)
				return
			}
		}
	} else {
		syncLeadStage(r, tx, brandID)
	}
	if err := audit(ctx, tx, actor, "subscription.assign", "subscription", subID, map[string]any{
		"brand_id": brandID, "plan": planName, "status": in.Status, "cycle": in.BillingCycle, "ends_at": ends, "invoice_id": invoiceID}); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": subID, "ends_at": ends, "invoice_id": invoiceID})
}

// subState is a locked subscription row.
type subState struct {
	ID, BrandID, PlanID, Status, Cycle string
	EndsAt                             time.Time
	ExtraUsers                         int
}

func lockSub(r *http.Request, q querier, id string) (subState, error) {
	var s subState
	err := q.QueryRow(r.Context(), `
		SELECT id::text, brand_id::text, plan_id::text, status, billing_cycle, ends_at, extra_users
		FROM crm.subscriptions WHERE id=$1::bigint FOR UPDATE`, id).Scan(&s.ID, &s.BrandID, &s.PlanID, &s.Status, &s.Cycle, &s.EndsAt, &s.ExtraUsers)
	return s, err
}

// ---------------- renew / extend / cancel / change plan ----------------

func (h *Handler) RenewSubscription(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Invoice bool `json:"invoice"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Invoice && !Can(actorOf(r).Role, "invoices.write") {
		httpx.Error(w, http.StatusForbidden, "you do not have permission to create invoices")
		return
	}
	ctx := r.Context()
	actor := actorOf(r).ID
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(ctx)
	s, err := lockSub(r, tx, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if s.Status == "cancelled" {
		conflict(w, "a cancelled subscription cannot be renewed; assign a plan instead")
		return
	}
	ends, err := applyPeriod(r, tx, s)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	var invoiceID string
	if in.Invoice {
		var name string
		var price, extraEach int64
		if err := tx.QueryRow(ctx, `
			SELECT p.name, CASE WHEN $2='yearly' THEN p.price_yearly ELSE p.price_monthly END,
			       CASE WHEN $2='yearly' THEN p.extra_user_yearly ELSE p.extra_user_monthly END
			FROM crm.plans p WHERE p.id=$1::bigint`, s.PlanID, s.Cycle).Scan(&name, &price, &extraEach); err != nil {
			httpx.Fail(w, err)
			return
		}
		lines := subscriptionLines(name, s.Cycle, price, s.ExtraUsers, extraEach, "renewal")
		invoiceID, _, err = createInvoiceLines(r, tx, actor, s.BrandID, s.ID, joinDesc(lines), lines, true)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	if err := audit(ctx, tx, actor, "subscription.renew", "subscription", id, map[string]any{"brand_id": s.BrandID, "ends_at": ends, "invoice_id": invoiceID}); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ends_at": ends, "invoice_id": invoiceID})
}

func (h *Handler) ExtendSubscription(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Days   int    `json:"days"`
		Reason string `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reason = clean(in.Reason)
	if in.Days < 1 || in.Days > 365 || tooLong(in.Reason, 300) {
		bad(w, "extend by 1 to 365 days")
		return
	}
	ctx := r.Context()
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(ctx)
	s, err := lockSub(r, tx, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if s.Status == "cancelled" {
		conflict(w, "a cancelled subscription cannot be extended")
		return
	}
	base := s.EndsAt
	if base.Before(time.Now()) {
		base = time.Now()
	}
	ends := base.Add(time.Duration(in.Days) * 24 * time.Hour)
	if _, err := tx.Exec(ctx, `UPDATE crm.subscriptions SET ends_at=$2 WHERE id=$1::bigint`, id, ends); err != nil {
		httpx.Fail(w, err)
		return
	}
	syncLeadStage(r, tx, s.BrandID)
	if err := audit(ctx, tx, actorOf(r).ID, "subscription.extend", "subscription", id, map[string]any{
		"brand_id": s.BrandID, "days": in.Days, "from": s.EndsAt, "to": ends, "reason": in.Reason}); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ends_at": ends})
}

func (h *Handler) CancelSubscription(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reason = clean(in.Reason)
	if tooLong(in.Reason, 300) {
		bad(w, "reason is too long")
		return
	}
	var brandID string
	err := h.DB.QueryRow(r.Context(), `UPDATE crm.subscriptions SET status='cancelled' WHERE id=$1::bigint AND status<>'cancelled' RETURNING brand_id::text`, id).Scan(&brandID)
	if err != nil {
		var exists bool
		_ = h.DB.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM crm.subscriptions WHERE id=$1::bigint)`, id).Scan(&exists)
		if exists {
			conflict(w, "this subscription is already cancelled")
			return
		}
		httpx.Fail(w, err)
		return
	}
	syncLeadStage(r, h.DB, brandID)
	h.auditNow(r, "subscription.cancel", "subscription", id, map[string]any{"brand_id": brandID, "reason": in.Reason})
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "cancelled"})
}

// ChangePlan closes the current subscription row and opens a new one on the new plan with the same end date,
// so the history shows every plan the restaurant has had.
func (h *Handler) ChangePlan(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		PlanID       string `json:"plan_id"`
		BillingCycle string `json:"billing_cycle"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if !httpx.IsID(in.PlanID) || (in.BillingCycle != "" && !oneOf(in.BillingCycle, "monthly", "yearly")) {
		bad(w, "choose a plan and a billing cycle")
		return
	}
	ctx := r.Context()
	var active bool
	var planName string
	if err := h.DB.QueryRow(ctx, `SELECT is_active, name FROM crm.plans WHERE id=$1::bigint`, in.PlanID).Scan(&active, &planName); err != nil {
		bad(w, "the chosen plan does not exist")
		return
	}
	if !active {
		bad(w, "the chosen plan is not active")
		return
	}
	actor := actorOf(r).ID
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(ctx)
	s, err := lockSub(r, tx, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if s.Status == "cancelled" {
		conflict(w, "this subscription is cancelled; assign a new plan to the restaurant instead")
		return
	}
	cycle := in.BillingCycle
	if cycle == "" {
		cycle = s.Cycle
	}
	if in.PlanID == s.PlanID && cycle == s.Cycle {
		bad(w, "the restaurant is already on this plan")
		return
	}
	// extra users stay only if the new plan sells them; otherwise the restaurant must fit the plan's own limit
	var sellsExtra bool
	if err := tx.QueryRow(ctx, `SELECT (CASE WHEN $2='yearly' THEN extra_user_yearly ELSE extra_user_monthly END) > 0 FROM crm.plans WHERE id=$1::bigint`, in.PlanID, cycle).Scan(&sellsExtra); err != nil {
		httpx.Fail(w, err)
		return
	}
	keep := 0
	if sellsExtra {
		keep = s.ExtraUsers
	}
	if msg, err := planFits(r, tx, s.BrandID, in.PlanID, keep); err != nil {
		httpx.Fail(w, err)
		return
	} else if msg != "" {
		conflict(w, msg)
		return
	}
	if _, err := tx.Exec(ctx, `UPDATE crm.subscriptions SET status='cancelled', ends_at=LEAST(ends_at, now()) WHERE id=$1::bigint`, id); err != nil {
		httpx.Fail(w, err)
		return
	}
	var newID string
	if err := tx.QueryRow(ctx, `
		INSERT INTO crm.subscriptions (brand_id, plan_id, status, billing_cycle, starts_at, ends_at, created_by, extra_users)
		VALUES ($1::bigint,$2::bigint,$3,$4,now(),$5,$6::bigint,$7) RETURNING id::text`,
		s.BrandID, in.PlanID, s.Status, cycle, s.EndsAt, actor, keep).Scan(&newID); err != nil {
		httpx.Fail(w, err)
		return
	}
	syncLeadStage(r, tx, s.BrandID)
	if err := audit(ctx, tx, actor, "subscription.change_plan", "subscription", newID, map[string]any{
		"brand_id": s.BrandID, "from_subscription": id, "plan": planName, "cycle": cycle, "extra_users": keep}); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"id": newID})
}
