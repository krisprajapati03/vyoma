package crm

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
)

// The POS keeps a restaurant working for this many days after the plan ends (same value as auth.graceDays).
const graceDays = 3

// permModule: permission code -> the plan module that unlocks it (built from auth.ModulePerms, the same table the POS uses)
var permModule = func() map[string]string {
	m := map[string]string{}
	for mod, codes := range auth.ModulePerms {
		for _, c := range codes {
			m[c] = mod
		}
	}
	return m
}()

type moduleRow struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	On       bool   `json:"on"`
	Core     bool   `json:"core"`
	Enforced bool   `json:"enforced"`
	Note     string `json:"note"`
}

type rolePerm struct {
	Code    string `json:"code"`
	Label   string `json:"label"`
	Blocked bool   `json:"blocked"`
	Why     string `json:"why"`
}

type roleAccess struct {
	Code        string     `json:"code"`
	Name        string     `json:"name"`
	App         string     `json:"app"`
	ActiveUsers int        `json:"active_users"`
	Perms       []rolePerm `json:"perms"`
}

// BrandOverview is the one-page truth about a tenant: plan, expiry, billing, modules and who can do what.
func (h *Handler) BrandOverview(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	now := time.Now()

	var brandActive bool
	var outlets, users int
	var planID, planName, planCode, rawStatus, eff, cycle *string
	var startsAt, endsAt *time.Time
	var pm, py, exM, exY *int64
	var maxO, maxU, extraUsers *int
	var featRaw []byte
	err := h.DB.QueryRow(ctx, `
		SELECT b.is_active,
		       (SELECT count(*) FROM core.outlets o WHERE o.brand_id=b.id AND o.status<>'closed'),
		       (SELECT count(*) FROM core.users u WHERE u.brand_id=b.id AND u.is_active),
		       cs.plan_id::text, cs.plan_name, cs.plan_code, cs.raw_status, cs.eff, cs.billing_cycle, cs.starts_at, cs.ends_at,
		       cs.price_monthly, cs.price_yearly, cs.max_outlets, cs.max_users,
		       (SELECT features::text FROM crm.plans WHERE id=cs.plan_id), cs.extra_users, cs.extra_user_monthly, cs.extra_user_yearly
		FROM core.brands b `+curSub+` WHERE b.id=$1::bigint`, id).
		Scan(&brandActive, &outlets, &users, &planID, &planName, &planCode, &rawStatus, &eff, &cycle, &startsAt, &endsAt,
			&pm, &py, &maxO, &maxU, &featRaw, &extraUsers, &exM, &exY)
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	// ---- can this tenant use the POS right now?
	state, reason := "ok", "Plan is running. Everyone can sign in."
	var accessUntil *time.Time
	switch {
	case !brandActive:
		state, reason = "blocked", "The restaurant is suspended. Nobody can sign in."
	case planID == nil:
		state, reason = "open", "No plan assigned yet, so nothing is restricted. Assign a plan or trial."
	case *rawStatus != "trial" && *rawStatus != "active":
		state, reason = "blocked", "The subscription is "+*rawStatus+". Nobody can sign in until a plan is assigned."
	case endsAt.After(now):
		t := endsAt.Add(graceDays * 24 * time.Hour)
		accessUntil = &t
	case endsAt.Add(graceDays * 24 * time.Hour).After(now):
		t := endsAt.Add(graceDays * 24 * time.Hour)
		accessUntil = &t
		state, reason = "grace", "The plan ended on "+endsAt.In(ist).Format("02 Jan 2006")+". Staff can still work until "+t.In(ist).Format("02 Jan 2006")+" (3 day grace), then they are locked out."
	default:
		state, reason = "blocked", "The plan ended on "+endsAt.In(ist).Format("02 Jan 2006")+" and the 3 day grace is over. Nobody can sign in. Renew or extend the plan."
	}
	usable := state == "ok" || state == "grace" || state == "open"

	// ---- modules
	flags := map[string]bool{}
	if len(featRaw) > 0 {
		var raw map[string]any
		_ = json.Unmarshal(featRaw, &raw)
		for k, v := range raw {
			if b, ok := v.(bool); ok {
				flags[k] = b
			}
		}
	}
	// same rule as the POS: a switch the plan does not mention is allowed; "open" means no plan = nothing limited
	planOn := func(k string) bool {
		if state == "open" {
			return true
		}
		on, mentioned := flags[k]
		if k == auth.BarcodeFeature { // an add-on: off unless the plan says so
			return usable && on
		}
		return usable && (!mentioned || on)
	}
	modules := []moduleRow{{Label: coreLabel, On: usable, Core: true, Enforced: true, Note: coreDesc}}
	seen := map[string]bool{"multi_outlet": true} // old flag, the outlet limit does that job now
	for _, m := range moduleCatalog {
		seen[m.Key] = true
		modules = append(modules, moduleRow{Key: m.Key, Label: m.Label, On: planOn(m.Key), Enforced: true, Note: m.Desc})
	}
	extra := []string{}
	for k := range flags {
		if !seen[k] {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	for _, k := range extra {
		modules = append(modules, moduleRow{Key: k, Label: strings.ReplaceAll(k, "_", " "), On: planOn(k), Note: "Custom switch. The POS does not use it."})
	}
	modOn := map[string]bool{}
	for _, m := range modules {
		if m.Key != "" {
			modOn[m.Key] = m.On
		}
	}

	// ---- who can do what
	descr := map[string]string{}
	prow, err := h.DB.Query(ctx, `SELECT code, description FROM core.permissions`)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	for prow.Next() {
		var c, d string
		if err := prow.Scan(&c, &d); err != nil {
			prow.Close()
			httpx.Fail(w, err)
			return
		}
		descr[c] = d
	}
	prow.Close()
	rrows, err := h.DB.Query(ctx, `
		SELECT r.code, r.name,
		       COALESCE(array_agg(rp.permission_code ORDER BY rp.permission_code) FILTER (WHERE rp.permission_code IS NOT NULL), '{}'),
		       (SELECT count(*) FROM core.users u WHERE u.brand_id=$1::bigint AND u.role_id=r.id AND u.is_active)
		FROM core.roles r LEFT JOIN core.role_permissions rp ON rp.role_id=r.id
		GROUP BY r.id, r.code, r.name
		ORDER BY CASE r.code WHEN 'owner' THEN 1 WHEN 'manager' THEN 2 WHEN 'cashier' THEN 3 WHEN 'waiter' THEN 4 WHEN 'kitchen' THEN 5 ELSE 6 END`, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	roles := []roleAccess{}
	for rrows.Next() {
		var ra roleAccess
		var codes []string
		if err := rrows.Scan(&ra.Code, &ra.Name, &codes, &ra.ActiveUsers); err != nil {
			rrows.Close()
			httpx.Fail(w, err)
			return
		}
		ra.App = "POS panel"
		ra.Perms = []rolePerm{}
		for _, c := range codes {
			if c == "panel.admin" {
				ra.App = "Admin panel"
			}
			if strings.HasPrefix(c, "panel.") || c == "table.view" {
				continue
			}
			p := rolePerm{Code: c, Label: descr[c]}
			if p.Label == "" {
				p.Label = c
			}
			if !usable {
				p.Blocked, p.Why = true, "Blocked: the tenant cannot sign in right now"
			} else if need, ok := permModule[c]; ok && !modOn[need] {
				p.Blocked, p.Why = true, "Blocked: the plan does not include the "+need+" module"
			}
			ra.Perms = append(ra.Perms, p)
		}
		roles = append(roles, ra)
	}
	rrows.Close()

	// ---- invoices
	irows, err := h.DB.Query(ctx, invoiceSelect+` WHERE i.brand_id=$1::bigint ORDER BY i.created_at DESC LIMIT 100`, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	all := []invoiceRow{}
	for irows.Next() {
		inv, err := scanInvoice(irows)
		if err != nil {
			irows.Close()
			httpx.Fail(w, err)
			return
		}
		all = append(all, inv)
	}
	irows.Close()
	var unpaid, overdue int
	var due, paidTotal int64
	for _, inv := range all {
		if inv.Status == "void" {
			continue
		}
		paidTotal += inv.Paid
		if inv.Status == "unpaid" {
			unpaid++
			due += inv.Total - inv.Paid
			if inv.Overdue {
				overdue++
			}
		}
	}
	var lastPaid *time.Time
	_ = h.DB.QueryRow(ctx, `SELECT max(p.created_at) FROM crm.payments p JOIN crm.invoices i ON i.id=p.invoice_id WHERE i.brand_id=$1::bigint`, id).Scan(&lastPaid)
	recent := all
	if len(recent) > 6 {
		recent = recent[:6]
	}

	billing, next := "", ""
	live := planID != nil && (*rawStatus == "trial" || *rawStatus == "active")
	switch {
	case overdue > 0:
		billing, next = "overdue", itoa(overdue)+" invoice(s) overdue, "+rupees(due)+" pending. Ask for payment."
	case unpaid > 0:
		billing, next = "payment_pending", itoa(unpaid)+" invoice(s) waiting for payment, "+rupees(due)+" pending."
	case planID == nil:
		billing, next = "no_plan", "No plan yet. Assign a plan or trial first."
	case live && *rawStatus == "trial" && len(all) == 0:
		billing, next = "trial_no_invoice", "On free trial and no invoice exists. Create the invoice before the trial ends, the plan turns active when it is paid."
	case live && *rawStatus == "active" && len(all) == 0:
		billing, next = "active_no_invoice", "The plan is active but there is no invoice at all. Create one so the books match."
	case live && *rawStatus == "trial":
		billing, next = "trial", "On free trial."
	case live:
		billing, next = "paid_up", "Everything is paid. Next renewal is due on "+endsAt.In(ist).Format("02 Jan 2006")+"."
	default:
		billing, next = "renew", "The plan ran out. Renew it and record the payment."
	}

	var current, seats map[string]any
	if planID != nil {
		each := *exM
		if *cycle == "yearly" {
			each = *exY
		}
		basePrice := *pm
		if *cycle == "yearly" {
			basePrice = *py
		}
		seats = map[string]any{
			"included": *maxU, "extra": *extraUsers, "allowed": *maxU + *extraUsers, "used": users,
			"extra_price": each, "offered": each > 0,
			"extra_cost": int64(*extraUsers) * each, "renewal_before_gst": basePrice + int64(*extraUsers)*each,
		}
		daysLeft := int(time.Until(*endsAt).Hours()/24 + 0.999)
		if time.Until(*endsAt) <= 0 {
			daysLeft = int(time.Until(*endsAt).Hours() / 24)
		}
		price := *pm
		if *cycle == "yearly" {
			price = *py
		}
		current = map[string]any{
			"plan_id": *planID, "plan": *planName, "code": *planCode, "status": *eff, "billing_cycle": *cycle,
			"starts_at": startsAt, "ends_at": endsAt, "days_left": daysLeft, "price": price,
			"max_outlets": *maxO, "max_users": *maxU,
		}
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"access":  map[string]any{"state": state, "reason": reason, "usable": usable, "until": accessUntil, "grace_days": graceDays},
		"current": current,
		"seats":   seats,
		"usage":   map[string]int{"outlets": outlets, "users": users},
		"modules": modules,
		"roles":   roles,
		"billing": map[string]any{
			"state": billing, "next_action": next, "invoice_count": len(all), "unpaid": unpaid, "overdue": overdue,
			"amount_due": due, "paid_total": paidTotal, "last_payment_at": lastPaid, "recent": recent,
		},
	})
}
