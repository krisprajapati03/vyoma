package auth

import (
	"context"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/crew/online-pos/backend/internal/httpx"
)

// PasswordReset is what the CRM "forgot password" needs. All values come from environment variables.
type PasswordReset struct {
	Send       func(ctx context.Context, to, subject, text string) error // nil = email is not set up
	CRMURL     string                                                    // public address of the CRM app; never taken from the request
	AdminEmail string                                                    // optional: where super admin links go instead of the login email
	LogLink    bool                                                      // local development only: print the link when email is not set up
}

const resetTTL = 30 * time.Minute

// the same answer whether the account exists or not, so nobody can find out which emails are registered
const resetSentMsg = "If this email belongs to a CRM account, a reset link has been sent."

// CRMForgotPassword: POST /api/crm/auth/forgot-password {email}
func (h *Handler) CRMForgotPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if email == "" || len(email) > 120 {
		httpx.Error(w, http.StatusBadRequest, "enter your email")
		return
	}
	cfg := h.Reset
	if cfg.CRMURL == "" || (cfg.Send == nil && !cfg.LogLink) {
		httpx.Error(w, http.StatusServiceUnavailable, "password reset by email is not set up yet. Ask a super admin to reset it")
		return
	}
	for _, key := range []string{"forgot-ip:" + clientIP(r), "forgot:" + email} {
		if h.limiter.blocked(key) {
			httpx.Error(w, http.StatusTooManyRequests, "too many attempts, try again later")
			return
		}
		h.limiter.fail(key)
	}
	// in the background: the answer takes the same time for a known and an unknown email
	go h.sendReset(email)
	httpx.JSON(w, http.StatusOK, map[string]string{"message": resetSentMsg})
}

func (h *Handler) sendReset(email string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg := h.Reset
	admin := strings.ToLower(cfg.AdminEmail)

	var id, login, name, role string
	err := h.DB.QueryRow(ctx, `
		SELECT id::text, email, name, role FROM crm.users
		WHERE is_active AND (lower(email)=$1 OR (role='super_admin' AND $1=$2))
		ORDER BY lower(email)=$1 DESC, id LIMIT 1`, email, admin).Scan(&id, &login, &name, &role)
	if err != nil {
		return // no such account
	}
	to := login
	if role == "super_admin" && admin != "" {
		to = cfg.AdminEmail
	}
	token, hash, err := NewOpaqueToken()
	if err != nil {
		log.Printf("password reset: %v", err)
		return
	}
	// only the newest link works
	if _, err := h.DB.Exec(ctx, `DELETE FROM crm.password_resets WHERE user_id=$1::bigint`, id); err != nil {
		log.Printf("password reset: %v", err)
		return
	}
	if _, err := h.DB.Exec(ctx, `INSERT INTO crm.password_resets (user_id, token_hash, expires_at) VALUES ($1::bigint,$2,$3)`,
		id, hash, time.Now().Add(resetTTL)); err != nil {
		log.Printf("password reset: %v", err)
		return
	}
	link := strings.TrimRight(cfg.CRMURL, "/") + "/reset-password#token=" + token
	if cfg.Send == nil {
		log.Printf("password reset link for %s (email is not set up, local only): %s", login, link)
		return
	}
	text := "Hello " + name + ",\n\nSomeone asked to reset the password of the Vyoma CRM account " + login +
		".\nOpen this link to choose a new password. It works once, for 30 minutes:\n\n" + link +
		"\n\nIf you did not ask for this, ignore this email. Your password stays the same."
	if err := cfg.Send(ctx, to, "Reset your Vyoma CRM password", text); err != nil {
		log.Printf("password reset email failed: %v", err)
	}
}

// CRMResetPassword: POST /api/crm/auth/reset-password {token, password}
func (h *Handler) CRMResetPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if len(in.Password) < 8 || len(in.Password) > 72 {
		httpx.Error(w, http.StatusBadRequest, "the new password must be 8 to 72 characters")
		return
	}
	newHash, err := HashPassword(in.Password)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "server error")
		return
	}
	ctx := r.Context()
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "server error")
		return
	}
	defer tx.Rollback(ctx)

	var id string
	if err := tx.QueryRow(ctx, `
		UPDATE crm.password_resets p SET used_at=now()
		FROM crm.users u
		WHERE p.token_hash=$1 AND p.used_at IS NULL AND p.expires_at > now() AND u.id=p.user_id AND u.is_active
		RETURNING u.id::text`, HashToken(in.Token)).Scan(&id); err != nil {
		httpx.Error(w, http.StatusBadRequest, "this link is old or already used. Ask for a new one")
		return
	}
	// new password, every old session signed out, and a line in the audit log
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE crm.users SET password_hash=$2 WHERE id=$1::bigint`, []any{id, newHash}},
		{`UPDATE core.refresh_tokens SET revoked_at=now() WHERE subject_type='crm_user' AND subject_id=$1::bigint AND revoked_at IS NULL`, []any{id}},
		{`INSERT INTO crm.audit_logs (crm_user_id, action, entity, entity_id) VALUES ($1::bigint,'team.password_reset_email','crm_user',$1::text)`, []any{id}},
	} {
		if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
			log.Printf("password reset: %v", err)
			httpx.Error(w, http.StatusInternalServerError, "server error")
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "server error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
