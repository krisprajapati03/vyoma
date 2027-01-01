package crm

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/crew/online-pos/backend/internal/httpx"
)

// brandProgress is what a restaurant has actually DONE in the POS, read straight from its own data.
// It answers "is this customer really using what we sold them?" without anyone typing anything.
type brandProgress struct {
	ID            string
	Name          string
	Sub           string // trial | active | expired | cancelled | none
	EndsAt        *time.Time
	CreatedAt     time.Time
	OwnerLoggedIn bool
	Items         int
	Tables        int
	Staff         int // active staff other than the owner
	PaidOrders    int
	LastOrderAt   *time.Time
}

// progressOf loads progress for one brand (id set) or for every brand (id empty).
func (h *Handler) progressOf(ctx context.Context, brandID string) ([]brandProgress, error) {
	rows, err := h.DB.Query(ctx, `
		SELECT b.id::text, b.name, COALESCE(cs.eff,'none'), cs.ends_at, b.created_at,
		       EXISTS (SELECT 1 FROM core.users u JOIN core.roles r ON r.id=u.role_id
		               WHERE u.brand_id=b.id AND r.code='owner' AND u.last_login_at IS NOT NULL),
		       (SELECT count(*) FROM catalog.items i WHERE i.brand_id=b.id AND i.is_active),
		       (SELECT count(*) FROM catalog.dining_tables t JOIN core.outlets o ON o.id=t.outlet_id WHERE o.brand_id=b.id AND t.is_active),
		       (SELECT count(*) FROM core.users u JOIN core.roles r ON r.id=u.role_id
		               WHERE u.brand_id=b.id AND u.is_active AND r.code<>'owner'),
		       (SELECT count(*) FROM pos.orders od JOIN core.outlets o ON o.id=od.outlet_id WHERE o.brand_id=b.id AND od.status='paid'),
		       (SELECT max(od.created_at) FROM pos.orders od JOIN core.outlets o ON o.id=od.outlet_id WHERE o.brand_id=b.id)
		FROM core.brands b `+curSub+`
		WHERE ($1='' OR b.id::text=$1)
		ORDER BY b.created_at DESC`, brandID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []brandProgress{}
	for rows.Next() {
		var p brandProgress
		if err := rows.Scan(&p.ID, &p.Name, &p.Sub, &p.EndsAt, &p.CreatedAt, &p.OwnerLoggedIn,
			&p.Items, &p.Tables, &p.Staff, &p.PaidOrders, &p.LastOrderAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

type activationStep struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Done   bool   `json:"done"`
	Detail string `json:"detail"`
	Hint   string `json:"hint"` // what the CRM person should tell / do when this step is not done
}

// steps is the setup path every restaurant must walk. The order is the order we expect them to do it in.
func (p brandProgress) steps() []activationStep {
	return []activationStep{
		{"login", "Owner signed in", p.OwnerLoggedIn, boolText(p.OwnerLoggedIn, "Owner has logged in", "Owner never signed in"),
			"Call the owner, confirm they received the login details (reset the password from Staff logins if needed)."},
		{"menu", "Menu added", p.Items > 0, countText(p.Items, "menu item"),
			"Owner must add categories and items after signing in, nobody can take orders before that."},
		{"tables", "Tables added", p.Tables > 0, countText(p.Tables, "table"),
			"Owner must add tables, the POS picks a table first."},
		{"staff", "Staff logins created", p.Staff > 0, countText(p.Staff, "staff login"),
			"Owner should create cashier / waiter / kitchen logins."},
		{"order", "First paid order", p.PaidOrders > 0, countText(p.PaidOrders, "paid order"),
			"Help them run one test order from table to bill."},
	}
}

func boolText(ok bool, yes, no string) string {
	if ok {
		return yes
	}
	return no
}

func countText(n int, noun string) string {
	if n == 0 {
		return "No " + noun + "s yet"
	}
	if n == 1 {
		return "1 " + noun
	}
	return itoa(n) + " " + noun + "s"
}

// firstOpen returns the first step that is not done, or nil when setup is complete.
func (p brandProgress) firstOpen() *activationStep {
	for _, s := range p.steps() {
		if !s.Done {
			s := s
			return &s
		}
	}
	return nil
}

// BrandActivation shows one restaurant's setup progress (used on the restaurant page).
func (h *Handler) BrandActivation(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	list, err := h.progressOf(r.Context(), id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if len(list) == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	p := list[0]
	steps := p.steps()
	done := 0
	for _, s := range steps {
		if s.Done {
			done++
		}
	}
	var orders7 int
	_ = h.DB.QueryRow(r.Context(), `
		SELECT count(*) FROM pos.orders od JOIN core.outlets o ON o.id=od.outlet_id
		WHERE o.brand_id=$1::bigint AND od.status='paid' AND od.created_at > now() - interval '7 days'`, id).Scan(&orders7)
	var lastLogin *time.Time
	_ = h.DB.QueryRow(r.Context(), `SELECT max(last_login_at) FROM core.users WHERE brand_id=$1::bigint`, id).Scan(&lastLogin)
	httpx.JSON(w, http.StatusOK, map[string]any{
		"steps": steps, "done": done, "total": len(steps), "complete": done == len(steps),
		"paid_orders": p.PaidOrders, "paid_orders_7d": orders7, "last_order_at": p.LastOrderAt, "last_login_at": lastLogin,
	})
}

// ---------------- dashboard: what needs attention + what just happened ----------------

type attention struct {
	Kind     string    `json:"kind"`     // lead | setup | trial | expired | invoice | ticket
	Severity string    `json:"severity"` // high | medium | low
	Title    string    `json:"title"`
	Detail   string    `json:"detail"`
	Link     string    `json:"link"`
	At       time.Time `json:"at"`
}

type activityRow struct {
	Actor  string    `json:"actor"`
	Action string    `json:"action"`
	Text   string    `json:"text"`
	Link   string    `json:"link"`
	At     time.Time `json:"at"`
}

var sevRank = map[string]int{"high": 0, "medium": 1, "low": 2}

func daysAgoText(t time.Time) string {
	d := int(time.Since(t).Hours() / 24)
	switch {
	case d <= 0:
		return "today"
	case d == 1:
		return "1 day ago"
	}
	return itoa(d) + " days ago"
}

// dashboardExtras adds the "journey", "attention" and "activity" sections. Each section is only built for
// roles that may see its data.
func (h *Handler) dashboardExtras(ctx context.Context, role string, out map[string]any) error {
	items := []attention{}
	now := time.Now()

	// ---- leads that nobody is working on
	if Can(role, "leads.view") {
		rows, err := h.DB.Query(ctx, `
			SELECT l.business_name, l.stage, COALESCE(u.name,''), l.owner_id IS NULL,
			       GREATEST(l.updated_at, COALESCE((SELECT max(n.created_at) FROM crm.lead_notes n WHERE n.lead_id=l.id), l.created_at))
			FROM crm.leads l LEFT JOIN crm.users u ON u.id=l.owner_id
			WHERE l.stage IN ('new','contacted','demo','demo_done') AND l.deleted_at IS NULL
			  AND NOT EXISTS (SELECT 1 FROM core.brands b WHERE b.lead_id=l.id)
			  AND (l.owner_id IS NULL
			       OR GREATEST(l.updated_at, COALESCE((SELECT max(n.created_at) FROM crm.lead_notes n WHERE n.lead_id=l.id), l.created_at)) < now() - interval '3 days')
			ORDER BY 5 LIMIT 15`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var name, stage, owner string
			var noOwner bool
			var last time.Time
			if err := rows.Scan(&name, &stage, &owner, &noOwner, &last); err != nil {
				rows.Close()
				return err
			}
			a := attention{Kind: "lead", Severity: "medium", Link: "/leads", At: last}
			if noOwner {
				a.Title, a.Detail = name+" has no owner", "New lead, assign it to someone so it is followed up."
			} else {
				a.Title, a.Detail = name+" is going cold", owner+" last touched it "+daysAgoText(last)+" (stage "+stage+")."
			}
			items = append(items, a)
		}
		rows.Close()
	}

	// ---- customers: setup stuck, trials ending, expired
	if Can(role, "brands.view") || Can(role, "subscriptions.view") {
		list, err := h.progressOf(ctx, "")
		if err != nil {
			return err
		}
		journey := map[string]int{"setting_up": 0, "trying": 0, "paying": 0, "expired": 0, "no_plan": 0}
		for _, p := range list {
			link := "/brands/" + p.ID
			switch p.Sub {
			case "active":
				journey["paying"]++
				// paying but dead: no order for 14 days
				if p.PaidOrders > 0 && p.LastOrderAt != nil && now.Sub(*p.LastOrderAt) > 14*24*time.Hour {
					items = append(items, attention{Kind: "setup", Severity: "medium", Link: link, At: *p.LastOrderAt,
						Title: p.Name + " stopped using the POS", Detail: "Paying customer, but no order since " + daysAgoText(*p.LastOrderAt) + ". Call them before they cancel."})
				}
			case "trial":
				open := p.firstOpen()
				if open == nil {
					journey["trying"]++
				} else {
					journey["setting_up"]++
				}
				left := 0
				if p.EndsAt != nil {
					left = int(time.Until(*p.EndsAt).Hours()/24 + 0.999)
				}
				age := int(now.Sub(p.CreatedAt).Hours() / 24)
				switch {
				case left <= 3 && open != nil:
					items = append(items, attention{Kind: "trial", Severity: "high", Link: link, At: p.CreatedAt,
						Title:  p.Name + ": trial ends in " + itoa(maxInt(left, 0)) + " day(s) and setup is not done",
						Detail: open.Label + " is pending. " + open.Hint})
				case left <= 3:
					items = append(items, attention{Kind: "trial", Severity: "high", Link: link, At: p.CreatedAt,
						Title:  p.Name + ": trial ends in " + itoa(maxInt(left, 0)) + " day(s)",
						Detail: "They are using the POS. Send the invoice and ask for payment now."})
				case open != nil && age >= 2:
					items = append(items, attention{Kind: "setup", Severity: "medium", Link: link, At: p.CreatedAt,
						Title:  p.Name + " is stuck in setup",
						Detail: "Onboarded " + daysAgoText(p.CreatedAt) + ". Pending: " + strings.ToLower(open.Label) + ". " + open.Hint})
				}
			case "expired":
				journey["expired"]++
				at := p.CreatedAt
				if p.EndsAt != nil {
					at = *p.EndsAt
				}
				items = append(items, attention{Kind: "expired", Severity: "high", Link: link, At: at,
					Title: p.Name + "'s plan has expired", Detail: "Ended " + daysAgoText(at) + ". Renew it or the restaurant loses access after the 3 day grace."})
			case "none":
				journey["no_plan"]++
				items = append(items, attention{Kind: "expired", Severity: "medium", Link: link, At: p.CreatedAt,
					Title: p.Name + " has no plan", Detail: "Assign a plan or trial from the restaurant page."})
			}
		}
		out["journey"] = journey
	}

	// ---- money
	if Can(role, "invoices.view") {
		rows, err := h.DB.Query(ctx, `
			SELECT i.id::text, i.invoice_no, b.name, i.total - COALESCE((SELECT SUM(amount) FROM crm.payments p WHERE p.invoice_id=i.id),0),
			       (now() AT TIME ZONE 'Asia/Kolkata')::date - i.due_on, i.due_on::timestamptz
			FROM crm.invoices i JOIN core.brands b ON b.id=i.brand_id
			WHERE i.status='unpaid' AND i.due_on < (now() AT TIME ZONE 'Asia/Kolkata')::date
			ORDER BY i.due_on LIMIT 15`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id, no, brand string
			var due int64
			var late int
			var dueOn time.Time
			if err := rows.Scan(&id, &no, &brand, &due, &late, &dueOn); err != nil {
				rows.Close()
				return err
			}
			items = append(items, attention{Kind: "invoice", Severity: "high", Link: "/invoices/" + id, At: dueOn,
				Title: brand + " owes money", Detail: "Invoice " + no + " is " + itoa(late) + " day(s) overdue, " + rupees(due) + " pending."})
		}
		rows.Close()
	}

	// ---- support
	if Can(role, "tickets.view") {
		rows, err := h.DB.Query(ctx, `
			SELECT t.id::text, t.id, t.subject, COALESCE(b.name,''), t.priority, t.assigned_to IS NULL, t.created_at
			FROM crm.tickets t LEFT JOIN core.brands b ON b.id=t.brand_id
			WHERE t.status IN ('open','in_progress') AND (t.priority IN ('high','urgent') OR t.assigned_to IS NULL)
			ORDER BY t.created_at LIMIT 15`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id, subject, brand, pr string
			var no int64
			var unassigned bool
			var at time.Time
			if err := rows.Scan(&id, &no, &subject, &brand, &pr, &unassigned, &at); err != nil {
				rows.Close()
				return err
			}
			sev := "medium"
			if pr == "urgent" || pr == "high" {
				sev = "high"
			}
			d := "Raised " + daysAgoText(at) + ", " + pr + " priority"
			if unassigned {
				d += ", nobody is assigned"
			}
			if brand != "" {
				d += ". Restaurant: " + brand
			}
			items = append(items, attention{Kind: "ticket", Severity: sev, Link: "/tickets/" + id, At: at,
				Title: "Ticket #" + itoa(int(no)) + ": " + subject, Detail: d + "."})
		}
		rows.Close()
	}

	// most urgent first, oldest first inside a level
	for i := 1; i < len(items); i++ {
		for j := i; j > 0; j-- {
			a, b := items[j-1], items[j]
			if sevRank[a.Severity] > sevRank[b.Severity] || (sevRank[a.Severity] == sevRank[b.Severity] && a.At.After(b.At)) {
				items[j-1], items[j] = b, a
			} else {
				break
			}
		}
	}
	if len(items) > 40 {
		items = items[:40]
	}
	out["attention"] = items

	// ---- recent activity (super admin: same rule as the audit log page)
	if Can(role, "audit.view") {
		rows, err := h.DB.Query(ctx, `
			SELECT COALESCE(u.name,'System'), a.action, COALESCE(a.entity,''), COALESCE(a.entity_id,''),
			       COALESCE(a.meta->>'brand', a.meta->>'brand_name', a.meta->>'business_name', ''), a.created_at
			FROM crm.audit_logs a LEFT JOIN crm.users u ON u.id=a.crm_user_id
			ORDER BY a.created_at DESC LIMIT 15`)
		if err != nil {
			return err
		}
		feed := []activityRow{}
		for rows.Next() {
			var actor, action, entity, eid, name string
			var at time.Time
			if err := rows.Scan(&actor, &action, &entity, &eid, &name, &at); err != nil {
				rows.Close()
				return err
			}
			link := ""
			switch entity {
			case "brand":
				link = "/brands/" + eid
			case "invoice":
				link = "/invoices/" + eid
			case "ticket":
				link = "/tickets/" + eid
			case "lead":
				link = "/leads"
			}
			feed = append(feed, activityRow{Actor: actor, Action: action, Text: describeAction(action, name), Link: link, At: at})
		}
		rows.Close()
		out["activity"] = feed
	}
	return nil
}

var actionText = map[string]string{
	"brand.onboard":                  "onboarded a restaurant",
	"brand.update":                   "edited restaurant details",
	"brand.suspend":                  "suspended a restaurant",
	"brand.activate":                 "re-activated a restaurant",
	"lead.create":                    "added a lead",
	"lead.update":                    "edited a lead",
	"lead.stage":                     "moved a lead",
	"lead.note":                      "wrote a lead note",
	"lead.delete":                    "deleted a lead",
	"lead.claim":                     "claimed a lead",
	"lead.activity":                  "logged a call or follow-up",
	"lead.reenquiry":                 "got a re-enquiry on a lead",
	"outlet.create":                  "added an outlet",
	"outlet.update":                  "edited an outlet",
	"outlet.status":                  "changed an outlet status",
	"subscription.assign":            "assigned a plan",
	"subscription.renew":             "renewed a subscription",
	"subscription.extend":            "extended a subscription",
	"subscription.cancel":            "cancelled a subscription",
	"subscription.change_plan":       "changed a plan",
	"invoice.create":                 "created an invoice",
	"invoice.void":                   "voided an invoice",
	"payment.record":                 "recorded a payment",
	"ticket.create":                  "opened a ticket",
	"restaurant_user.reset_password": "reset a restaurant password",
	"restaurant_user.reset_pin":      "reset a restaurant PIN",
}

func describeAction(action, name string) string {
	t, ok := actionText[action]
	if !ok {
		t = strings.ReplaceAll(action, ".", " ")
	}
	if name != "" {
		t += ": " + name
	}
	return t
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// rupees formats paise as "Rs 1,234" for plain-text messages.
func rupees(paise int64) string {
	s := itoa(int(paise / 100))
	var out []byte
	for i, c := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, c)
	}
	return "Rs " + string(out)
}
