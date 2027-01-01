package crm

import (
	"net/http"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
)

type brandRow struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	OwnerName string     `json:"owner_name"`
	Phone     string     `json:"phone"`
	Email     string     `json:"email"`
	IsActive  bool       `json:"is_active"`
	CreatedAt time.Time  `json:"created_at"`
	Outlets   int        `json:"outlets"`
	Users     int        `json:"users"`
	Plan      string     `json:"plan"`
	SubStatus string     `json:"sub_status"`
	SubEndsAt *time.Time `json:"sub_ends_at"`
}

func (h *Handler) ListBrands(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	search, state, sub := clean(q.Get("q")), q.Get("state"), q.Get("sub_status")
	limit, offset := pageParams(r, 200, 500)
	rows, err := h.DB.Query(r.Context(), `
		SELECT b.id::text, b.name, COALESCE(b.owner_name,''), COALESCE(b.phone,''), COALESCE(b.email,''), b.is_active, b.created_at,
		       (SELECT count(*) FROM core.outlets o WHERE o.brand_id=b.id AND o.status<>'closed'),
		       (SELECT count(*) FROM core.users u WHERE u.brand_id=b.id AND u.is_active),
		       COALESCE(cs.plan_name,''), COALESCE(cs.eff,'none'), cs.ends_at
		FROM core.brands b `+curSub+`
		WHERE ($1='' OR b.name ILIKE $1 OR b.owner_name ILIKE $1 OR b.phone ILIKE $1 OR b.email ILIKE $1)
		  AND ($2='' OR ($2='active' AND b.is_active) OR ($2='suspended' AND NOT b.is_active))
		  AND ($3='' OR COALESCE(cs.eff,'none')=$3)
		ORDER BY b.created_at DESC LIMIT $4 OFFSET $5`, likeOrEmpty(search), state, sub, limit, offset)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []brandRow{}
	for rows.Next() {
		var b brandRow
		if err := rows.Scan(&b.ID, &b.Name, &b.OwnerName, &b.Phone, &b.Email, &b.IsActive, &b.CreatedAt,
			&b.Outlets, &b.Users, &b.Plan, &b.SubStatus, &b.SubEndsAt); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, b)
	}
	httpx.JSON(w, http.StatusOK, out)
}

type outletRow struct {
	ID        string    `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Address   string    `json:"address"`
	City      string    `json:"city"`
	StateCode string    `json:"state_code"`
	Phone     string    `json:"phone"`
	Status    string    `json:"status"`
	Users     int       `json:"users"`
	CreatedAt time.Time `json:"created_at"`
}

type subRow struct {
	ID           string    `json:"id"`
	BrandID      string    `json:"brand_id,omitempty"`
	Brand        string    `json:"brand,omitempty"`
	PlanID       string    `json:"plan_id"`
	Plan         string    `json:"plan"`
	Status       string    `json:"status"`
	BillingCycle string    `json:"billing_cycle"`
	StartsAt     time.Time `json:"starts_at"`
	EndsAt       time.Time `json:"ends_at"`
	DaysLeft     int       `json:"days_left"`
	Price        int64     `json:"price"` // paise for one billing cycle, before GST
	CreatedBy    string    `json:"created_by"`
	CreatedAt    time.Time `json:"created_at"`
	ExtraUsers   int       `json:"extra_users"`
}

const subSelect = `
	SELECT s.id::text, s.brand_id::text, b.name, s.plan_id::text, p.name, ` + effStatus + `, s.billing_cycle, s.starts_at, s.ends_at,
	       CASE WHEN s.billing_cycle='yearly' THEN p.price_yearly ELSE p.price_monthly END,
	       COALESCE(cu.name,''), s.created_at, s.extra_users
	FROM crm.subscriptions s JOIN crm.plans p ON p.id=s.plan_id JOIN core.brands b ON b.id=s.brand_id
	LEFT JOIN crm.users cu ON cu.id=s.created_by`

type rowScanner interface{ Scan(...any) error }

func scanSub(row rowScanner) (subRow, error) {
	var s subRow
	err := row.Scan(&s.ID, &s.BrandID, &s.Brand, &s.PlanID, &s.Plan, &s.Status, &s.BillingCycle, &s.StartsAt, &s.EndsAt,
		&s.Price, &s.CreatedBy, &s.CreatedAt, &s.ExtraUsers)
	s.DaysLeft = int(time.Until(s.EndsAt).Hours() / 24)
	if time.Until(s.EndsAt) > 0 {
		s.DaysLeft = int(time.Until(s.EndsAt).Hours()/24 + 0.999)
	}
	return s, err
}

func (h *Handler) GetBrand(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	var b brandRow
	var legal string
	var leadID *string
	var leadName string
	var maxOutlets, maxUsers *int
	var showFoodType, billResequencing bool
	businessType := "restaurant"
	_ = h.DB.QueryRow(ctx, `SELECT show_food_type, business_type, bill_resequencing_enabled FROM core.brands WHERE id=$1::bigint`, id).
		Scan(&showFoodType, &businessType, &billResequencing)
	err := h.DB.QueryRow(ctx, `
		SELECT b.id::text, b.name, COALESCE(b.legal_name,''), COALESCE(b.owner_name,''), COALESCE(b.phone,''), COALESCE(b.email,''),
		       b.is_active, b.created_at,
		       (SELECT count(*) FROM core.outlets o WHERE o.brand_id=b.id AND o.status<>'closed'),
		       (SELECT count(*) FROM core.users u WHERE u.brand_id=b.id AND u.is_active),
		       COALESCE(cs.plan_name,''), COALESCE(cs.eff,'none'), cs.ends_at, cs.max_outlets, cs.max_users,
		       b.lead_id::text, COALESCE((SELECT business_name FROM crm.leads WHERE id=b.lead_id),'')
		FROM core.brands b `+curSub+` WHERE b.id=$1::bigint`, id).
		Scan(&b.ID, &b.Name, &legal, &b.OwnerName, &b.Phone, &b.Email, &b.IsActive, &b.CreatedAt,
			&b.Outlets, &b.Users, &b.Plan, &b.SubStatus, &b.SubEndsAt, &maxOutlets, &maxUsers, &leadID, &leadName)
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	outlets := []outletRow{}
	rows, err := h.DB.Query(ctx, `
		SELECT o.id::text, o.code, o.name, COALESCE(o.address,''), COALESCE(o.city,''), COALESCE(o.state_code,''), COALESCE(o.phone,''),
		       o.status, (SELECT count(*) FROM core.user_outlets uo JOIN core.users u ON u.id=uo.user_id WHERE uo.outlet_id=o.id AND u.is_active), o.created_at
		FROM core.outlets o WHERE o.brand_id=$1::bigint ORDER BY o.created_at`, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	for rows.Next() {
		var o outletRow
		if err := rows.Scan(&o.ID, &o.Code, &o.Name, &o.Address, &o.City, &o.StateCode, &o.Phone, &o.Status, &o.Users, &o.CreatedAt); err != nil {
			rows.Close()
			httpx.Fail(w, err)
			return
		}
		outlets = append(outlets, o)
	}
	rows.Close()

	subs := []subRow{}
	rows, err = h.DB.Query(ctx, subSelect+` WHERE s.brand_id=$1::bigint ORDER BY s.created_at DESC`, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	for rows.Next() {
		s, err := scanSub(rows)
		if err != nil {
			rows.Close()
			httpx.Fail(w, err)
			return
		}
		subs = append(subs, s)
	}
	rows.Close()

	roleCounts := map[string]int{}
	rows, err = h.DB.Query(ctx, `
		SELECT r.code, count(*) FROM core.users u JOIN core.roles r ON r.id=u.role_id WHERE u.brand_id=$1::bigint AND u.is_active GROUP BY r.code`, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	for rows.Next() {
		var c string
		var n int
		if err := rows.Scan(&c, &n); err != nil {
			rows.Close()
			httpx.Fail(w, err)
			return
		}
		roleCounts[c] = n
	}
	rows.Close()

	var openTickets int
	_ = h.DB.QueryRow(ctx, `SELECT count(*) FROM crm.tickets WHERE brand_id=$1::bigint AND status IN ('open','in_progress')`, id).Scan(&openTickets)

	httpx.JSON(w, http.StatusOK, map[string]any{
		"brand": b, "legal_name": legal, "lead_id": leadID, "lead_name": leadName,
		"max_outlets": maxOutlets, "max_users": maxUsers, "show_food_type": showFoodType,
		"business_type": businessType, "bill_resequencing_enabled": billResequencing,
		"outlets": outlets, "subscriptions": subs, "staff_by_role": roleCounts, "open_tickets": openTickets,
	})
}

type brandIn struct {
	Name      string `json:"name"`
	LegalName string `json:"legal_name"`
	OwnerName string `json:"owner_name"`
	Phone     string `json:"phone"`
	Email     string `json:"email"`
	// show the veg / non-veg marks on the guest QR menu; nil = leave as it is
	ShowFoodType *bool `json:"show_food_type"`
	// restaurant (hotel) or kirana (shop); "" = leave as it is
	BusinessType string `json:"business_type"`
}

func (h *Handler) UpdateBrand(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in brandIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Name, in.LegalName, in.OwnerName, in.Phone, in.Email = clean(in.Name), clean(in.LegalName), clean(in.OwnerName), clean(in.Phone), clean(in.Email)
	switch {
	case in.Name == "" || tooLong(in.Name, 120):
		bad(w, "enter the restaurant name")
		return
	case tooLong(in.LegalName, 160) || tooLong(in.OwnerName, 80):
		bad(w, "a name is too long")
		return
	case in.Phone != "" && !phoneRe.MatchString(in.Phone):
		bad(w, "enter a valid phone number")
		return
	case in.Email != "" && !emailRe.MatchString(in.Email):
		bad(w, "enter a valid email address")
		return
	case in.BusinessType != "" && !oneOf(in.BusinessType, businessTypes...):
		bad(w, "business type must be restaurant or kirana")
		return
	}
	tag, err := h.DB.Exec(r.Context(), `
		UPDATE core.brands SET name=$2, legal_name=NULLIF($3,''), owner_name=NULLIF($4,''), phone=NULLIF($5,''), email=NULLIF($6,''),
		       show_food_type=COALESCE($7, show_food_type), business_type=COALESCE(NULLIF($8,''), business_type) WHERE id=$1::bigint`,
		id, in.Name, in.LegalName, in.OwnerName, in.Phone, in.Email, in.ShowFoodType, in.BusinessType)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	h.auditNow(r, "brand.update", "brand", id, in)
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) SetBrandActive(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		IsActive *bool  `json:"is_active"`
		Reason   string `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reason = clean(in.Reason)
	if in.IsActive == nil || tooLong(in.Reason, 300) {
		bad(w, "say whether the restaurant is active (reason up to 300 characters)")
		return
	}
	tag, err := h.DB.Exec(r.Context(), `UPDATE core.brands SET is_active=$2 WHERE id=$1::bigint`, id, *in.IsActive)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	action := "brand.suspend"
	if *in.IsActive {
		action = "brand.activate"
	}
	h.auditNow(r, action, "brand", id, map[string]any{"reason": in.Reason})
	httpx.JSON(w, http.StatusOK, map[string]bool{"is_active": *in.IsActive})
}

// SetBillResequencing is a separate switch from ordinary brand edits (gated by its own permission,
// held only by super_admin): it turns Bill Deletion & Resequencing on or off for ONE restaurant.
// Off is the default for every brand, old or new; turning it on here never touches any other brand.
func (h *Handler) SetBillResequencing(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Enabled == nil {
		bad(w, "say whether bill resequencing should be on or off")
		return
	}
	tag, err := h.DB.Exec(r.Context(), `UPDATE core.brands SET bill_resequencing_enabled=$2 WHERE id=$1::bigint`, id, *in.Enabled)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	h.auditNow(r, "brand.bill_resequencing", "brand", id, map[string]any{"enabled": *in.Enabled})
	httpx.JSON(w, http.StatusOK, map[string]bool{"bill_resequencing_enabled": *in.Enabled})
}

// ---------------- outlets ----------------

type outletIn struct {
	Name      string `json:"name"`
	Code      string `json:"code"`
	City      string `json:"city"`
	StateCode string `json:"state_code"`
	Phone     string `json:"phone"`
	Address   string `json:"address"`
}

func (in *outletIn) validate(needCode bool) string {
	in.Name, in.Code, in.City, in.StateCode, in.Phone, in.Address = clean(in.Name), upper(clean(in.Code)), clean(in.City), clean(in.StateCode), clean(in.Phone), clean(in.Address)
	switch {
	case in.Name == "" || tooLong(in.Name, 120):
		return "enter the outlet name"
	case needCode && !codeRe.MatchString(in.Code):
		return "outlet code must be 2 to 8 letters or digits, for example MAIN"
	case in.City == "" || tooLong(in.City, 60):
		return "enter the outlet city"
	case !stateRe.MatchString(in.StateCode):
		return "enter the 2 digit GST state code, for example 27"
	case in.Phone != "" && !phoneRe.MatchString(in.Phone):
		return "enter a valid phone number"
	case tooLong(in.Address, 300):
		return "address is too long"
	}
	return ""
}

// planRoom checks how many more outlets the brand's plan allows. ok=false means the message is the reason.
func (h *Handler) planRoom(r *http.Request, q querier, brandID string) (bool, string, error) {
	var maxOutlets *int
	var plan string
	var used int
	err := q.QueryRow(r.Context(), `
		SELECT cs.max_outlets, COALESCE(cs.plan_name,''), (SELECT count(*) FROM core.outlets o WHERE o.brand_id=b.id AND o.status<>'closed')
		FROM core.brands b `+curSub+` WHERE b.id=$1::bigint`, brandID).Scan(&maxOutlets, &plan, &used)
	if err != nil {
		return false, "", err
	}
	if maxOutlets == nil {
		return false, "assign a plan to this restaurant before adding outlets", nil
	}
	if used >= *maxOutlets {
		return false, "the " + plan + " plan allows only " + itoa(*maxOutlets) + " outlet(s). Change the plan first.", nil
	}
	return true, "", nil
}

func (h *Handler) AddOutlet(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in outletIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	if msg := in.validate(true); msg != "" {
		bad(w, msg)
		return
	}
	var exists bool
	if err := h.DB.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM core.brands WHERE id=$1::bigint)`, id).Scan(&exists); err != nil || !exists {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	if okRoom, msg, err := h.planRoom(r, h.DB, id); err != nil {
		httpx.Fail(w, err)
		return
	} else if !okRoom {
		conflict(w, msg)
		return
	}
	var oid string
	err := h.DB.QueryRow(r.Context(), `
		INSERT INTO core.outlets (brand_id, code, name, address, city, state_code, phone, status)
		VALUES ($1::bigint,$2,$3,NULLIF($4,''),$5,$6,NULLIF($7,''),'trial') RETURNING id::text`,
		id, in.Code, in.Name, in.Address, in.City, in.StateCode, in.Phone).Scan(&oid)
	if err != nil {
		httpx.Fail(w, err) // duplicate code -> "this already exists"
		return
	}
	h.auditNow(r, "outlet.create", "outlet", oid, map[string]any{"brand_id": id, "name": in.Name, "code": in.Code})
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": oid})
}

func (h *Handler) UpdateOutlet(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in outletIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	if msg := in.validate(false); msg != "" {
		bad(w, msg)
		return
	}
	tag, err := h.DB.Exec(r.Context(), `
		UPDATE core.outlets SET name=$2, address=NULLIF($3,''), city=$4, state_code=$5, phone=NULLIF($6,'') WHERE id=$1::bigint`,
		id, in.Name, in.Address, in.City, in.StateCode, in.Phone)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	h.auditNow(r, "outlet.update", "outlet", id, map[string]any{"name": in.Name, "city": in.City, "state_code": in.StateCode})
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) SetOutletStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reason = clean(in.Reason)
	if !oneOf(in.Status, "active", "suspended", "closed") || tooLong(in.Reason, 300) {
		bad(w, "status must be active, suspended or closed")
		return
	}
	var brandID, old string
	if err := h.DB.QueryRow(r.Context(), `SELECT brand_id::text, status FROM core.outlets WHERE id=$1::bigint`, id).Scan(&brandID, &old); err != nil {
		httpx.Fail(w, err)
		return
	}
	if old == "closed" && in.Status != "closed" {
		if okRoom, msg, err := h.planRoom(r, h.DB, brandID); err != nil {
			httpx.Fail(w, err)
			return
		} else if !okRoom {
			conflict(w, msg)
			return
		}
	}
	if _, err := h.DB.Exec(r.Context(), `UPDATE core.outlets SET status=$2 WHERE id=$1::bigint`, id, in.Status); err != nil {
		httpx.Fail(w, err)
		return
	}
	h.auditNow(r, "outlet.status", "outlet", id, map[string]any{"from": old, "to": in.Status, "reason": in.Reason, "brand_id": brandID})
	httpx.JSON(w, http.StatusOK, map[string]string{"status": in.Status})
}

// ---------------- restaurant users: password / PIN reset (support) ----------------

type restUser struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Email       string     `json:"email"`
	Phone       string     `json:"phone"`
	Role        string     `json:"role"`
	IsActive    bool       `json:"is_active"`
	HasPassword bool       `json:"has_password"`
	HasPIN      bool       `json:"has_pin"`
	LastLoginAt *time.Time `json:"last_login_at"`
}

func (h *Handler) BrandUsers(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	rows, err := h.DB.Query(r.Context(), `
		SELECT u.id::text, u.name, COALESCE(u.email,''), COALESCE(u.phone,''), r.code, u.is_active,
		       COALESCE(u.password_hash,'')<>'', COALESCE(u.pin_hash,'')<>'', u.last_login_at
		FROM core.users u JOIN core.roles r ON r.id=u.role_id WHERE u.brand_id=$1::bigint
		ORDER BY u.is_active DESC, r.code, u.name`, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []restUser{}
	for rows.Next() {
		var u restUser
		if err := rows.Scan(&u.ID, &u.Name, &u.Email, &u.Phone, &u.Role, &u.IsActive, &u.HasPassword, &u.HasPIN, &u.LastLoginAt); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, u)
	}
	httpx.JSON(w, http.StatusOK, out)
}

// ResetRestaurantUser sets a new random password or PIN and signs the user out everywhere.
func (h *Handler) ResetRestaurantUser(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Kind string `json:"kind"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if !oneOf(in.Kind, "password", "pin") {
		bad(w, "choose password or pin")
		return
	}
	var brandID, name, email string
	if err := h.DB.QueryRow(r.Context(), `SELECT brand_id::text, name, COALESCE(email,'') FROM core.users WHERE id=$1::bigint`, id).Scan(&brandID, &name, &email); err != nil {
		httpx.Fail(w, err)
		return
	}
	secret := tempPassword()
	col := "password_hash"
	if in.Kind == "pin" {
		secret, col = tempPIN(), "pin_hash"
	}
	hash, err := auth.HashPassword(secret)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	if _, err := tx.Exec(r.Context(), `UPDATE core.users SET `+col+`=$2 WHERE id=$1::bigint`, id, hash); err != nil {
		httpx.Fail(w, err)
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE core.refresh_tokens SET revoked_at=now() WHERE subject_type='user' AND subject_id=$1::bigint AND revoked_at IS NULL`, id); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := audit(r.Context(), tx, actorOf(r).ID, "restaurant_user.reset_"+in.Kind, "user", id, map[string]any{"brand_id": brandID, "user": name, "email": email}); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"kind": in.Kind, "temp_secret": secret, "name": name, "email": email})
}
