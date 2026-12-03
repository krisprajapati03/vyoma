package crm

import (
	"math"
	"net/http"
	"time"

	"github.com/crew/online-pos/backend/internal/httpx"
)

// SetExtraUsers sets how many users a restaurant has bought on top of its plan.
//
// Rules (kept simple on purpose):
//   - allowed users = plan.max_users + subscription.extra_users
//   - adding users needs a plan that sells them (extra user price above 0)
//   - on a PAID, running subscription the new users are charged for the rest of the current period
//     (prorated, plus GST) as a one-off invoice; every later renewal invoice carries the extra users as its own line
//   - on a free trial nothing is charged now, the first paid invoice includes them
//   - removing users takes effect now, there is no refund, and the renewal is billed for fewer users;
//     it is refused while more people are active than the new limit allows
//
// With "preview": true nothing is saved, the caller only sees what it would cost.
func (h *Handler) SetExtraUsers(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		ExtraUsers *int `json:"extra_users"`
		Preview    bool `json:"preview"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.ExtraUsers == nil || *in.ExtraUsers < 0 || *in.ExtraUsers > 1000 {
		bad(w, "enter how many extra users (0 to 1000)")
		return
	}
	want := *in.ExtraUsers
	ctx := r.Context()
	actor := actorOf(r).ID
	now := time.Now()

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
		conflict(w, "this subscription is cancelled; assign a plan first")
		return
	}
	var planName string
	var maxU, users int
	var each int64
	if err := tx.QueryRow(ctx, `
		SELECT p.name, p.max_users, CASE WHEN $2='yearly' THEN p.extra_user_yearly ELSE p.extra_user_monthly END,
		       (SELECT count(*) FROM core.users u WHERE u.brand_id=$3::bigint AND u.is_active)
		FROM crm.plans p WHERE p.id=$1::bigint`, s.PlanID, s.Cycle, s.BrandID).Scan(&planName, &maxU, &each, &users); err != nil {
		httpx.Fail(w, err)
		return
	}
	delta := want - s.ExtraUsers
	switch {
	case delta == 0:
		bad(w, "this restaurant already has "+itoa(want)+" extra user(s)")
		return
	case delta > 0 && each <= 0:
		conflict(w, "the "+planName+" plan does not sell extra users. Set the extra user price on the Plans page, or move the restaurant to a bigger plan.")
		return
	case delta < 0 && users > maxU+want:
		conflict(w, itoa(users)+" users are active but the new limit would be "+itoa(maxU+want)+". Disable "+itoa(users-maxU-want)+" user(s) first (Staff logins), then lower the extra users.")
		return
	}

	// charge for the rest of the current period, only on a running PAID subscription
	var charge int64
	var daysLeft int
	note := ""
	switch {
	case delta < 0:
		note = "Takes effect now. There is no refund; the next renewal is billed for " + itoa(want) + " extra user(s)."
	case s.Status == "trial":
		note = "The restaurant is on a free trial, so nothing is charged now. The first paid invoice will include " + itoa(want) + " extra user(s)."
	case s.Status == "active" && s.EndsAt.After(now):
		start := s.EndsAt.AddDate(0, -1, 0)
		if s.Cycle == "yearly" {
			start = s.EndsAt.AddDate(-1, 0, 0)
		}
		frac := float64(s.EndsAt.Sub(now)) / float64(s.EndsAt.Sub(start))
		frac = math.Min(1, math.Max(0, frac))
		charge = int64(math.Round(float64(delta) * float64(each) * frac))
		daysLeft = int(s.EndsAt.Sub(now).Hours()/24 + 0.999)
		note = "Charged for the " + itoa(daysLeft) + " day(s) left in this period. Renewals will bill " + itoa(want) + " extra user(s) in full."
	default:
		note = "The plan has ended. Renew it first; the renewal invoice will include " + itoa(want) + " extra user(s)."
	}
	tax := gstOf(charge, gstBP)
	out := map[string]any{
		"previous": s.ExtraUsers, "extra_users": want, "delta": delta, "allowed_users": maxU + want, "per_user": each,
		"charge": charge, "tax": tax, "total": charge + tax, "days_left": daysLeft, "note": note, "preview": in.Preview,
	}
	if in.Preview {
		httpx.JSON(w, http.StatusOK, out)
		return
	}

	if _, err := tx.Exec(ctx, `UPDATE crm.subscriptions SET extra_users=$2 WHERE id=$1::bigint`, id, want); err != nil {
		httpx.Fail(w, err)
		return
	}
	invoiceID := ""
	if charge > 0 {
		desc := itoa(delta) + " extra user(s) x " + rupees(each) + ", prorated until " + s.EndsAt.In(ist).Format("02 Jan 2006")
		invoiceID, _, err = createInvoiceLines(r, tx, actor, s.BrandID, s.ID, desc, []feeLine{{desc, charge}}, true)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	if err := audit(ctx, tx, actor, "subscription.extra_users", "subscription", id, map[string]any{
		"brand_id": s.BrandID, "from": s.ExtraUsers, "to": want, "charge": charge, "invoice_id": invoiceID}); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		httpx.Fail(w, err)
		return
	}
	out["invoice_id"] = invoiceID
	httpx.JSON(w, http.StatusOK, out)
}
