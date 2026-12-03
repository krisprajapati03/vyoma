package crm

import (
	"net/http"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
)

type teamUser struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
}

func (h *Handler) ListTeam(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.Query(r.Context(), `SELECT id::text, name, email, role, is_active, created_at FROM crm.users ORDER BY is_active DESC, name`)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []teamUser{}
	for rows.Next() {
		var u teamUser
		if err := rows.Scan(&u.ID, &u.Name, &u.Email, &u.Role, &u.IsActive, &u.CreatedAt); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, u)
	}
	httpx.JSON(w, http.StatusOK, out)
}

type teamIn struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Role     string `json:"role"`
	IsActive *bool  `json:"is_active"`
}

func (in *teamIn) validate() string {
	in.Name, in.Email = clean(in.Name), clean(in.Email)
	switch {
	case in.Name == "" || tooLong(in.Name, 80):
		return "enter the person's name"
	case !emailRe.MatchString(in.Email) || tooLong(in.Email, 120):
		return "enter a valid email address"
	case !validRole(in.Role):
		return "choose a role: super_admin, sales, support or finance"
	}
	return ""
}

func (h *Handler) CreateTeamUser(w http.ResponseWriter, r *http.Request) {
	var in teamIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	if msg := in.validate(); msg != "" {
		bad(w, msg)
		return
	}
	pw := tempPassword()
	hash, err := auth.HashPassword(pw)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	var id string
	err = h.DB.QueryRow(r.Context(), `INSERT INTO crm.users (name, email, password_hash, role) VALUES ($1,$2,$3,$4) RETURNING id::text`,
		in.Name, in.Email, hash, in.Role).Scan(&id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	h.auditNow(r, "team.create", "crm_user", id, map[string]any{"email": in.Email, "role": in.Role})
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id, "email": in.Email, "temp_password": pw})
}

// activeAdmins counts active super admins other than the given user.
func (h *Handler) otherAdmins(r *http.Request, except string) int {
	var n int
	_ = h.DB.QueryRow(r.Context(), `SELECT count(*) FROM crm.users WHERE role='super_admin' AND is_active AND id::text<>$1`, except).Scan(&n)
	return n
}

func (h *Handler) UpdateTeamUser(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in teamIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	if msg := in.validate(); msg != "" {
		bad(w, msg)
		return
	}
	var oldRole string
	var oldActive bool
	if err := h.DB.QueryRow(r.Context(), `SELECT role, is_active FROM crm.users WHERE id=$1::bigint`, id).Scan(&oldRole, &oldActive); err != nil {
		httpx.Fail(w, err)
		return
	}
	active := oldActive
	if in.IsActive != nil {
		active = *in.IsActive
	}
	self := id == actorOf(r).ID
	if self && !active {
		conflict(w, "you cannot disable your own account")
		return
	}
	if self && in.Role != oldRole {
		conflict(w, "you cannot change your own role")
		return
	}
	if oldRole == "super_admin" && (in.Role != "super_admin" || !active) && h.otherAdmins(r, id) == 0 {
		conflict(w, "there must be at least one active super admin")
		return
	}
	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	if _, err := tx.Exec(r.Context(), `UPDATE crm.users SET name=$2, email=$3, role=$4, is_active=$5 WHERE id=$1::bigint`, id, in.Name, in.Email, in.Role, active); err != nil {
		httpx.Fail(w, err)
		return
	}
	if !active {
		if _, err := tx.Exec(r.Context(), `UPDATE core.refresh_tokens SET revoked_at=now() WHERE subject_type='crm_user' AND subject_id=$1::bigint AND revoked_at IS NULL`, id); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	if err := audit(r.Context(), tx, actorOf(r).ID, "team.update", "crm_user", id, map[string]any{"role": in.Role, "from_role": oldRole, "is_active": active, "email": in.Email}); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	h.flushCache()
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) ResetTeamPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	pw := tempPassword()
	hash, err := auth.HashPassword(pw)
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
	var email string
	if err := tx.QueryRow(r.Context(), `UPDATE crm.users SET password_hash=$2 WHERE id=$1::bigint RETURNING email`, id, hash).Scan(&email); err != nil {
		httpx.Fail(w, err)
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE core.refresh_tokens SET revoked_at=now() WHERE subject_type='crm_user' AND subject_id=$1::bigint AND revoked_at IS NULL`, id); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := audit(r.Context(), tx, actorOf(r).ID, "team.reset_password", "crm_user", id, map[string]any{"email": email}); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"email": email, "temp_password": pw})
}

// ChangeOwnPassword lets any CRM user choose a new password (needed after receiving a temporary one).
func (h *Handler) ChangeOwnPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if len(in.New) < 8 || len(in.New) > 72 {
		bad(w, "the new password must be 8 to 72 characters")
		return
	}
	me := actorOf(r).ID
	var hash string
	if err := h.DB.QueryRow(r.Context(), `SELECT password_hash FROM crm.users WHERE id=$1::bigint`, me).Scan(&hash); err != nil {
		httpx.Fail(w, err)
		return
	}
	if !auth.CheckPassword(hash, in.Current) {
		httpx.Error(w, http.StatusForbidden, "your current password is wrong")
		return
	}
	nh, err := auth.HashPassword(in.New)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if _, err := h.DB.Exec(r.Context(), `UPDATE crm.users SET password_hash=$2 WHERE id=$1::bigint`, me, nh); err != nil {
		httpx.Fail(w, err)
		return
	}
	h.auditNow(r, "team.change_password", "crm_user", me, nil)
	w.WriteHeader(http.StatusNoContent)
}

// ---------------- audit log view ----------------

type auditRow struct {
	ID       int64     `json:"id"`
	UserID   *string   `json:"user_id"`
	User     string    `json:"user"`
	Action   string    `json:"action"`
	Entity   string    `json:"entity"`
	EntityID string    `json:"entity_id"`
	Meta     any       `json:"meta"`
	At       time.Time `json:"created_at"`
}

func (h *Handler) ListAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	user, action, entity, search := q.Get("user_id"), clean(q.Get("action")), clean(q.Get("entity")), clean(q.Get("q"))
	from, to := q.Get("from"), q.Get("to")
	if user != "" && !httpx.IsID(user) {
		bad(w, "invalid user")
		return
	}
	for _, d := range []string{from, to} {
		if d != "" {
			if _, err := time.Parse("2006-01-02", d); err != nil {
				bad(w, "dates must look like 2026-04-30")
				return
			}
		}
	}
	limit, offset := pageParams(r, 100, 500)
	where := `
		WHERE ($1='' OR a.crm_user_id::text=$1) AND ($2='' OR a.action ILIKE $2) AND ($3='' OR a.entity=$3)
		  AND ($4='' OR a.entity_id ILIKE $4 OR a.meta::text ILIKE $4)
		  AND ($5='' OR (a.created_at AT TIME ZONE 'Asia/Kolkata')::date >= $5::date)
		  AND ($6='' OR (a.created_at AT TIME ZONE 'Asia/Kolkata')::date <= $6::date)`
	args := []any{user, likeOrEmpty(action), entity, likeOrEmpty(search), from, to}
	var total int
	if err := h.DB.QueryRow(r.Context(), `SELECT count(*) FROM crm.audit_logs a`+where, args...).Scan(&total); err != nil {
		httpx.Fail(w, err)
		return
	}
	rows, err := h.DB.Query(r.Context(), `
		SELECT a.id, a.crm_user_id::text, COALESCE(u.name,'System'), a.action, COALESCE(a.entity,''), COALESCE(a.entity_id,''), a.meta, a.created_at
		FROM crm.audit_logs a LEFT JOIN crm.users u ON u.id=a.crm_user_id`+where+`
		ORDER BY a.id DESC LIMIT $7 OFFSET $8`, append(args, limit, offset)...)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []auditRow{}
	for rows.Next() {
		var a auditRow
		if err := rows.Scan(&a.ID, &a.UserID, &a.User, &a.Action, &a.Entity, &a.EntityID, &a.Meta, &a.At); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, a)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out, "total": total})
}
