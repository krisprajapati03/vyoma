package crm

import (
	"net/http"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
)

type onboardIn struct {
	LeadID string `json:"lead_id"`
	Brand  struct {
		Name      string `json:"name"`
		LegalName string `json:"legal_name"`
	} `json:"brand"`
	Outlet struct {
		Name      string `json:"name"`
		Code      string `json:"code"`
		City      string `json:"city"`
		StateCode string `json:"state_code"`
		Phone     string `json:"phone"`
		Address   string `json:"address"`
	} `json:"outlet"`
	Owner struct {
		Name  string `json:"name"`
		Email string `json:"email"`
		Phone string `json:"phone"`
	} `json:"owner"`
	// restaurant (hotel) or kirana (shop). Decided here, when the lead becomes a customer; it drives which features exist.
	BusinessType string `json:"business_type"`
	PlanID       string `json:"plan_id"`
	TrialDays    int    `json:"trial_days"`
	BillingCycle string `json:"billing_cycle"`
}

// Onboard creates brand + first outlet + owner user + trial subscription in ONE transaction.
// The temporary password is returned once and never stored in plain text.
func (h *Handler) Onboard(w http.ResponseWriter, r *http.Request) {
	var in onboardIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Brand.Name, in.Brand.LegalName = clean(in.Brand.Name), clean(in.Brand.LegalName)
	o := &in.Outlet
	o.Name, o.Code, o.City, o.StateCode, o.Phone, o.Address = clean(o.Name), upper(clean(o.Code)), clean(o.City), clean(o.StateCode), clean(o.Phone), clean(o.Address)
	in.Owner.Name, in.Owner.Email, in.Owner.Phone = clean(in.Owner.Name), clean(in.Owner.Email), clean(in.Owner.Phone)
	if in.TrialDays == 0 {
		in.TrialDays = 14
	}
	if in.BillingCycle == "" {
		in.BillingCycle = "monthly"
	}
	if in.BusinessType == "" {
		in.BusinessType = "restaurant"
	}
	if o.Code == "" {
		o.Code = "MAIN"
	}
	if o.Name == "" && in.Brand.Name != "" {
		o.Name = in.Brand.Name + " - Main"
	}
	switch {
	case !httpx.IsID(in.LeadID):
		// Rule: every restaurant starts from a lead, so the sales pipeline always matches the customer list.
		bad(w, "pick the lead you are converting (add the lead first if it is not in the list)")
	case in.Brand.Name == "" || tooLong(in.Brand.Name, 120):
		bad(w, "enter the restaurant (brand) name")
	case tooLong(in.Brand.LegalName, 160):
		bad(w, "legal name is too long")
	case o.Name == "" || tooLong(o.Name, 120):
		bad(w, "enter the outlet name")
	case !codeRe.MatchString(o.Code):
		bad(w, "outlet code must be 2 to 8 letters or digits, for example MAIN")
	case o.City == "" || tooLong(o.City, 60):
		bad(w, "enter the outlet city")
	case !stateRe.MatchString(o.StateCode):
		bad(w, "enter the 2 digit GST state code, for example 27 for Maharashtra")
	case o.Phone != "" && !phoneRe.MatchString(o.Phone):
		bad(w, "enter a valid outlet phone number")
	case tooLong(o.Address, 300):
		bad(w, "address is too long")
	case in.Owner.Name == "" || tooLong(in.Owner.Name, 80):
		bad(w, "enter the owner's name")
	case !emailRe.MatchString(in.Owner.Email) || tooLong(in.Owner.Email, 120):
		bad(w, "enter a valid owner email (it is the owner's login)")
	case !phoneRe.MatchString(in.Owner.Phone):
		bad(w, "enter a valid owner phone number")
	case !oneOf(in.BusinessType, businessTypes...):
		bad(w, "choose the business type: restaurant / hotel or kirana / shop")
	case !httpx.IsID(in.PlanID):
		bad(w, "choose a plan")
	case in.TrialDays < 1 || in.TrialDays > 90:
		bad(w, "trial days must be between 1 and 90")
	case !oneOf(in.BillingCycle, "monthly", "yearly"):
		bad(w, "billing cycle must be monthly or yearly")
	default:
		h.doOnboard(w, r, &in)
	}
}

func upper(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 32
		}
	}
	return string(b)
}

func (h *Handler) doOnboard(w http.ResponseWriter, r *http.Request, in *onboardIn) {
	ctx := r.Context()
	o := &in.Outlet

	var planName string
	var planActive bool
	if err := h.DB.QueryRow(ctx, `SELECT name, is_active FROM crm.plans WHERE id=$1::bigint`, in.PlanID).Scan(&planName, &planActive); err != nil {
		bad(w, "the chosen plan does not exist")
		return
	}
	if !planActive {
		bad(w, "the chosen plan is not active")
		return
	}
	var taken bool
	if err := h.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM core.users WHERE lower(email)=lower($1))`, in.Owner.Email).Scan(&taken); err != nil {
		httpx.Fail(w, err)
		return
	}
	if taken {
		conflict(w, "a restaurant user with this email already exists")
		return
	}
	var leadName string
	var linked bool
	err0 := h.DB.QueryRow(ctx, `SELECT business_name, EXISTS (SELECT 1 FROM core.brands WHERE lead_id=leads.id) FROM crm.leads WHERE id=$1::bigint AND deleted_at IS NULL`, in.LeadID).Scan(&leadName, &linked)
	if err0 != nil {
		bad(w, "the lead does not exist")
		return
	}
	if linked {
		conflict(w, "this lead was already converted to a restaurant")
		return
	}

	pw := tempPassword()
	hash, err := auth.HashPassword(pw)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	actor := actorOf(r).ID
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(ctx)

	leadArg := in.LeadID
	var brandID, outletID, userID string
	endsAt := time.Now().Add(time.Duration(in.TrialDays) * 24 * time.Hour)
	steps := []func() error{
		func() error {
			return tx.QueryRow(ctx, `
				INSERT INTO core.brands (name, legal_name, owner_name, phone, email, lead_id, business_type)
				VALUES ($1, NULLIF($2,''), $3, $4, $5, $6::bigint, $7) RETURNING id::text`,
				in.Brand.Name, in.Brand.LegalName, in.Owner.Name, in.Owner.Phone, in.Owner.Email, leadArg, in.BusinessType).Scan(&brandID)
		},
		func() error {
			return tx.QueryRow(ctx, `
				INSERT INTO core.outlets (brand_id, code, name, address, city, state_code, phone, status)
				VALUES ($1::bigint,$2,$3,NULLIF($4,''),$5,$6,NULLIF($7,''),'trial') RETURNING id::text`,
				brandID, o.Code, o.Name, o.Address, o.City, o.StateCode, o.Phone).Scan(&outletID)
		},
		func() error {
			return tx.QueryRow(ctx, `
				INSERT INTO core.users (brand_id, name, email, phone, password_hash, role_id)
				SELECT $1::bigint, $2, $3, $4, $5, r.id FROM core.roles r WHERE r.code='owner'
				RETURNING id::text`, brandID, in.Owner.Name, in.Owner.Email, in.Owner.Phone, hash).Scan(&userID)
		},
		func() error {
			_, err := tx.Exec(ctx, `INSERT INTO core.user_outlets (user_id, outlet_id) VALUES ($1::bigint,$2::bigint)`, userID, outletID)
			return err
		},
		func() error {
			_, err := tx.Exec(ctx, `
				INSERT INTO crm.subscriptions (brand_id, plan_id, status, billing_cycle, starts_at, ends_at, created_by)
				VALUES ($1::bigint,$2::bigint,'trial',$3,now(),$4,$5::bigint)`, brandID, in.PlanID, in.BillingCycle, endsAt, actor)
			return err
		},
	}
	for _, step := range steps {
		if err := step(); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	// the lead is now a customer on trial (a "lost" lead that comes back is revived too)
	if _, err := tx.Exec(ctx, `UPDATE crm.leads SET stage='trial', lost_reason=NULL WHERE id=$1::bigint AND stage<>'paid'`, in.LeadID); err != nil {
		httpx.Fail(w, err)
		return
	}
	if _, err := tx.Exec(ctx, `INSERT INTO crm.lead_notes (lead_id, author_id, body) VALUES ($1::bigint,$2::bigint,$3)`,
		in.LeadID, actor, "Converted to restaurant "+in.Brand.Name+" ("+itoa(in.TrialDays)+" day trial on "+planName+")"); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := audit(ctx, tx, actor, "brand.onboard", "brand", brandID, map[string]any{
		"brand": in.Brand.Name, "outlet": o.Name, "outlet_code": o.Code, "owner_email": in.Owner.Email,
		"plan": planName, "trial_days": in.TrialDays, "lead_id": in.LeadID, "business_type": in.BusinessType,
	}); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{
		"brand_id": brandID, "outlet_id": outletID, "user_id": userID,
		"owner_email": in.Owner.Email, "temp_password": pw, "trial_ends_at": endsAt,
	})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
