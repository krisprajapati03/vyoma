// Package staff manages restaurant users.
//
// Roles are FIXED for every restaurant (owner, manager, cashier, waiter, kitchen).
// Owners cannot edit what a role may do; they only choose which role a person has.
//
//	owner   may add: manager, cashier, waiter, kitchen
//	manager may add: cashier, waiter, kitchen
//
// Other safety rules: the owner role is never assigned through the API, nobody can
// disable or demote themselves, and managers only see staff of their own outlets.
package staff

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Handler struct {
	DB    *pgxpool.Pool
	Flush func() // clears the permission cache after a change
}

func New(db *pgxpool.Pool, flush func()) *Handler { return &Handler{DB: db, Flush: flush} }

func caller(r *http.Request) *auth.Claims { return auth.FromContext(r.Context()) }
func isOwner(c *auth.Claims) bool         { return c.Role == "owner" }

func has(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// rolesCallerMayGive is the fixed rule above.
func rolesCallerMayGive(c *auth.Claims) []string {
	if isOwner(c) {
		return []string{"manager", "cashier", "waiter", "kitchen"}
	}
	return []string{"cashier", "waiter", "kitchen"}
}

// ======================= roles (read only) =======================

type role struct {
	ID         string `json:"id"`
	Code       string `json:"code"`
	Name       string `json:"name"`
	Panel      string `json:"panel"`      // which app/panel this role opens
	Assignable bool   `json:"assignable"` // may the caller give this role
}

var panelOf = map[string]string{
	"owner": "Admin", "manager": "Admin", "cashier": "POS", "waiter": "Waiter", "kitchen": "Kitchen",
}

func (h *Handler) ListRoles(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.Query(r.Context(), `
		SELECT id::text, code, name FROM core.roles
		ORDER BY CASE code WHEN 'owner' THEN 0 WHEN 'manager' THEN 1 WHEN 'cashier' THEN 2 WHEN 'waiter' THEN 3 ELSE 4 END`)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	may := rolesCallerMayGive(caller(r))
	out := []role{}
	for rows.Next() {
		var x role
		if err := rows.Scan(&x.ID, &x.Code, &x.Name); err != nil {
			httpx.Fail(w, err)
			return
		}
		x.Panel = panelOf[x.Code]
		x.Assignable = has(may, x.Code)
		out = append(out, x)
	}
	httpx.JSON(w, http.StatusOK, out)
}

// ======================= users =======================

type user struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Email       string     `json:"email"`
	Phone       string     `json:"phone"`
	RoleID      string     `json:"role_id"`
	RoleCode    string     `json:"role_code"`
	RoleName    string     `json:"role_name"`
	IsActive    bool       `json:"is_active"`
	HasPIN      bool       `json:"has_pin"`
	HasPassword bool       `json:"has_password"`
	OutletIDs   []string   `json:"outlet_ids"`
	LastLoginAt *time.Time `json:"last_login_at"`
}

func (h *Handler) ListUsers(w http.ResponseWriter, r *http.Request) {
	c := caller(r)
	rows, err := h.DB.Query(r.Context(), `
		SELECT u.id::text, u.name, COALESCE(u.email,''), COALESCE(u.phone,''), r.id::text, r.code, r.name,
		       u.is_active, COALESCE(u.pin_hash,'')<>'', COALESCE(u.password_hash,'')<>'',
		       COALESCE((SELECT array_agg(outlet_id::text) FROM core.user_outlets WHERE user_id=u.id), '{}'),
		       u.last_login_at
		FROM core.users u JOIN core.roles r ON r.id=u.role_id
		WHERE u.brand_id=$1::bigint
		  AND ($3 OR u.id=$2::bigint OR EXISTS (SELECT 1 FROM core.user_outlets uo WHERE uo.user_id=u.id AND uo.outlet_id::text = ANY($4)))
		ORDER BY u.is_active DESC, u.name`, c.BrandID, c.Subject, isOwner(c), c.OutletIDs)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []user{}
	for rows.Next() {
		var u user
		if err := rows.Scan(&u.ID, &u.Name, &u.Email, &u.Phone, &u.RoleID, &u.RoleCode, &u.RoleName,
			&u.IsActive, &u.HasPIN, &u.HasPassword, &u.OutletIDs, &u.LastLoginAt); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, u)
	}
	httpx.JSON(w, http.StatusOK, out)
}

type userIn struct {
	Name      string   `json:"name"`
	Email     string   `json:"email"`
	Phone     string   `json:"phone"`
	Password  string   `json:"password"`
	PIN       string   `json:"pin"`
	RoleID    string   `json:"role_id"`
	OutletIDs []string `json:"outlet_ids"`
	IsActive  *bool    `json:"is_active"`
}

var (
	emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	pinRe   = regexp.MustCompile(`^[0-9]{4,6}$`)
	phoneRe = regexp.MustCompile(`^[0-9+\-\s]{7,15}$`)
)

func (in *userIn) valid(w http.ResponseWriter, creating bool) bool {
	in.Name = strings.TrimSpace(in.Name)
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	in.Phone = strings.TrimSpace(in.Phone)
	var msg string
	switch {
	case in.Name == "" || len(in.Name) > 80:
		msg = "name is required"
	case !httpx.IsID(in.RoleID):
		msg = "choose a role"
	case in.Email != "" && !emailRe.MatchString(in.Email):
		msg = "email is not valid"
	case in.Phone != "" && !phoneRe.MatchString(in.Phone):
		msg = "phone number is not valid"
	case in.Password != "" && (len(in.Password) < 8 || len(in.Password) > 72):
		msg = "password must be 8 to 72 characters"
	case in.Password != "" && in.Email == "":
		msg = "an email is needed for password login"
	case in.PIN != "" && !pinRe.MatchString(in.PIN):
		msg = "PIN must be 4 to 6 digits"
	case creating && in.Password == "" && in.PIN == "":
		msg = "set a password (with email) or a PIN so this person can sign in"
	case len(in.OutletIDs) == 0:
		msg = "assign at least one outlet"
	}
	for _, o := range in.OutletIDs {
		if !httpx.IsID(o) {
			msg = "invalid outlet"
		}
	}
	if msg != "" {
		httpx.Error(w, http.StatusBadRequest, msg)
		return false
	}
	return true
}

// assignable: the role must be a global role this caller may give (never owner).
func (h *Handler) assignable(r *http.Request, roleID string) bool {
	var code string
	err := h.DB.QueryRow(r.Context(), `SELECT code FROM core.roles WHERE id=$1::bigint`, roleID).Scan(&code)
	return err == nil && has(rolesCallerMayGive(caller(r)), code)
}

func (h *Handler) outletsAllowed(r *http.Request, ids []string) bool {
	for _, o := range ids {
		if !has(caller(r).OutletIDs, o) {
			return false
		}
	}
	return true
}

func (h *Handler) planLimitReached(r *http.Request) bool {
	var max, used int
	err := h.DB.QueryRow(r.Context(), `
		SELECT p.max_users + s.extra_users, (SELECT count(*) FROM core.users WHERE brand_id=$1::bigint AND is_active)
		FROM crm.subscriptions s JOIN crm.plans p ON p.id=s.plan_id
		WHERE s.brand_id=$1::bigint AND s.status IN ('trial','active') AND s.ends_at > now()
		ORDER BY s.ends_at DESC LIMIT 1`, caller(r).BrandID).Scan(&max, &used)
	return err == nil && used >= max // no subscription row = no limit (local/dev)
}

func hashOrEmpty(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	return auth.HashPassword(v)
}

func (h *Handler) CreateUser(w http.ResponseWriter, r *http.Request) {
	var in userIn
	if !httpx.Decode(w, r, &in) || !in.valid(w, true) {
		return
	}
	if !h.assignable(r, in.RoleID) {
		httpx.Error(w, http.StatusForbidden, "you cannot assign this role")
		return
	}
	if !h.outletsAllowed(r, in.OutletIDs) {
		httpx.Error(w, http.StatusForbidden, "you cannot assign that outlet")
		return
	}
	if h.planLimitReached(r) {
		httpx.Error(w, http.StatusForbidden, "your staff limit is reached. Contact support to add extra users or upgrade your plan")
		return
	}
	pw, err1 := hashOrEmpty(in.Password)
	pin, err2 := hashOrEmpty(in.PIN)
	if err1 != nil || err2 != nil {
		httpx.Error(w, http.StatusInternalServerError, "server error")
		return
	}

	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	var id string
	err = tx.QueryRow(r.Context(), `
		INSERT INTO core.users (brand_id, name, email, phone, password_hash, pin_hash, role_id)
		VALUES ($1::bigint,$2,NULLIF($3,''),NULLIF($4,''),NULLIF($5,''),NULLIF($6,''),$7::bigint) RETURNING id::text`,
		caller(r).BrandID, in.Name, in.Email, in.Phone, pw, pin, in.RoleID).Scan(&id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if _, err := tx.Exec(r.Context(),
		`INSERT INTO core.user_outlets (user_id, outlet_id) SELECT $1::bigint, unnest($2::bigint[])`, id, in.OutletIDs); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (h *Handler) UpdateUser(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in userIn
	if !httpx.Decode(w, r, &in) || !in.valid(w, false) {
		return
	}
	c := caller(r)

	// the target must be in my brand AND visible to me
	var targetRole, targetRoleID string
	err := h.DB.QueryRow(r.Context(), `
		SELECT r.code, r.id::text FROM core.users u JOIN core.roles r ON r.id=u.role_id
		WHERE u.id=$1::bigint AND u.brand_id=$2::bigint
		  AND ($3 OR u.id=$4::bigint OR EXISTS (SELECT 1 FROM core.user_outlets uo WHERE uo.user_id=u.id AND uo.outlet_id::text = ANY($5)))`,
		id, c.BrandID, isOwner(c), c.Subject, c.OutletIDs).Scan(&targetRole, &targetRoleID)
	if err == pgx.ErrNoRows {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	self := id == c.Subject
	// a manager may only edit staff they could have created; the owner may edit anyone
	if !isOwner(c) && !self && !has(rolesCallerMayGive(c), targetRole) {
		httpx.Error(w, http.StatusForbidden, "you cannot edit this person")
		return
	}
	active := true
	if in.IsActive != nil {
		active = *in.IsActive
	}
	if self && !active {
		httpx.Error(w, http.StatusForbidden, "you cannot disable your own account")
		return
	}
	if in.RoleID != targetRoleID {
		if self || targetRole == "owner" {
			httpx.Error(w, http.StatusForbidden, "this person's role cannot be changed")
			return
		}
		if !h.assignable(r, in.RoleID) {
			httpx.Error(w, http.StatusForbidden, "you cannot assign this role")
			return
		}
	}
	if !h.outletsAllowed(r, in.OutletIDs) {
		httpx.Error(w, http.StatusForbidden, "you cannot assign that outlet")
		return
	}
	pw, err1 := hashOrEmpty(in.Password)
	pin, err2 := hashOrEmpty(in.PIN)
	if err1 != nil || err2 != nil {
		httpx.Error(w, http.StatusInternalServerError, "server error")
		return
	}

	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	// empty password / PIN means "leave as it is"
	if _, err := tx.Exec(r.Context(), `
		UPDATE core.users SET name=$2, email=NULLIF($3,''), phone=NULLIF($4,''), role_id=$5::bigint, is_active=$6,
		       password_hash=COALESCE(NULLIF($7,''), password_hash), pin_hash=COALESCE(NULLIF($8,''), pin_hash)
		WHERE id=$1::bigint`, id, in.Name, in.Email, in.Phone, in.RoleID, active, pw, pin); err != nil {
		httpx.Fail(w, err)
		return
	}
	// only touch the outlets I am allowed to manage
	if _, err := tx.Exec(r.Context(),
		`DELETE FROM core.user_outlets WHERE user_id=$1::bigint AND outlet_id::text = ANY($2)`, id, c.OutletIDs); err != nil {
		httpx.Fail(w, err)
		return
	}
	if _, err := tx.Exec(r.Context(),
		`INSERT INTO core.user_outlets (user_id, outlet_id) SELECT $1::bigint, unnest($2::bigint[]) ON CONFLICT DO NOTHING`, id, in.OutletIDs); err != nil {
		httpx.Fail(w, err)
		return
	}
	if !active {
		// a disabled person is signed out everywhere
		if _, err := tx.Exec(r.Context(),
			`UPDATE core.refresh_tokens SET revoked_at=now() WHERE subject_type='user' AND subject_id=$1::bigint AND revoked_at IS NULL`, id); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	h.Flush()
	w.WriteHeader(http.StatusNoContent)
}
