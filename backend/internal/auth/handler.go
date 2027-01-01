package auth

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Handler struct {
	DB         *pgxpool.Pool
	Tokens     *Tokens
	RefreshTTL time.Duration
	IP         *IPAccess // per-outlet network lock (nil = no lock)
	Reset      PasswordReset // CRM "forgot password"
	limiter    *failLimiter
}

func NewHandler(db *pgxpool.Pool, t *Tokens, refreshTTL time.Duration, ip *IPAccess) *Handler {
	return &Handler{DB: db, Tokens: t, RefreshTTL: refreshTTL, IP: ip, limiter: newFailLimiter(5, 15*time.Minute)}
}

type tokenResponse struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	User         userInfo  `json:"user"`
}

type userInfo struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Role    string   `json:"role"`
	BrandID string   `json:"brand_id,omitempty"`
	Perms   []string `json:"perms,omitempty"`
	Outlets []string `json:"outlets,omitempty"`
}

// ---------------- POS staff: email + password ----------------

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Password, App string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	if !validApp(in.App) {
		httpx.Error(w, http.StatusBadRequest, "unknown app")
		return
	}
	key := "login:" + strings.ToLower(in.Email) + ":" + clientIP(r)
	if h.limiter.blocked(key) {
		httpx.Error(w, http.StatusTooManyRequests, "too many attempts, try again later")
		return
	}
	var id, hash string
	err := h.DB.QueryRow(r.Context(),
		`SELECT id, COALESCE(password_hash,'') FROM core.users WHERE lower(email)=lower($1) AND is_active`, in.Email).Scan(&id, &hash)
	if err != nil || hash == "" || !CheckPassword(hash, in.Password) {
		h.limiter.fail(key)
		httpx.Error(w, http.StatusUnauthorized, "wrong email or password")
		return
	}
	h.limiter.reset(key)
	h.issueForUser(w, r, id, in.App)
}

// ---------------- POS staff: quick PIN login on shared devices ----------------

func (h *Handler) PinLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserID string `json:"user_id"`
		PIN    string `json:"pin"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if !httpx.IsID(in.UserID) {
		httpx.Error(w, http.StatusBadRequest, "invalid user")
		return
	}
	key := "pin:" + in.UserID + ":" + clientIP(r)
	if h.limiter.blocked(key) {
		httpx.Error(w, http.StatusTooManyRequests, "too many attempts, try again later")
		return
	}
	var hash string
	err := h.DB.QueryRow(r.Context(),
		`SELECT COALESCE(pin_hash,'') FROM core.users WHERE id=$1::bigint AND is_active`, in.UserID).Scan(&hash)
	if err != nil || hash == "" || !CheckPassword(hash, in.PIN) {
		h.limiter.fail(key)
		httpx.Error(w, http.StatusUnauthorized, "wrong PIN")
		return
	}
	h.limiter.reset(key)
	// PIN sign-in exists for shared devices, so it only works in the POS app
	h.issueForUser(w, r, in.UserID, "pos")
}

// ---------------- CRM staff ----------------

func (h *Handler) CRMLogin(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Password string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	key := "crm:" + strings.ToLower(in.Email) + ":" + clientIP(r)
	if h.limiter.blocked(key) {
		httpx.Error(w, http.StatusTooManyRequests, "too many attempts, try again later")
		return
	}
	var id, name, role, hash string
	err := h.DB.QueryRow(r.Context(),
		`SELECT id, name, role, password_hash FROM crm.users WHERE lower(email)=lower($1) AND is_active`, in.Email).
		Scan(&id, &name, &role, &hash)
	if err != nil || !CheckPassword(hash, in.Password) {
		h.limiter.fail(key)
		httpx.Error(w, http.StatusUnauthorized, "wrong email or password")
		return
	}
	h.limiter.reset(key)
	h.respond(w, r.Context(), "crm_user", id, "crm", Claims{Kind: KindCRM, Role: role}, userInfo{ID: id, Name: name, Role: role})
}

// ---------------- refresh / logout ----------------

func (h *Handler) Refresh(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RefreshToken string `json:"refresh_token"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	ctx := r.Context()
	var subjType, subjID, app string
	// rotate: a refresh token works once
	err := h.DB.QueryRow(ctx, `
		UPDATE core.refresh_tokens SET revoked_at = now()
		WHERE token_hash=$1 AND revoked_at IS NULL AND expires_at > now()
		RETURNING subject_type, subject_id::text, COALESCE(app,'')`, HashToken(in.RefreshToken)).Scan(&subjType, &subjID, &app)
	if err != nil {
		httpx.Error(w, http.StatusUnauthorized, "session expired, please login again")
		return
	}
	if subjType == "user" {
		h.issueForUser(w, r, subjID, app)
		return
	}
	var name, role string
	if err := h.DB.QueryRow(ctx, `SELECT name, role FROM crm.users WHERE id=$1::bigint AND is_active`, subjID).Scan(&name, &role); err != nil {
		httpx.Error(w, http.StatusUnauthorized, "account disabled")
		return
	}
	h.respond(w, ctx, "crm_user", subjID, "crm", Claims{Kind: KindCRM, Role: role}, userInfo{ID: subjID, Name: name, Role: role})
}

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RefreshToken string `json:"refresh_token"`
	}
	if httpx.Decode(w, r, &in) {
		_, _ = h.DB.Exec(r.Context(), `UPDATE core.refresh_tokens SET revoked_at=now() WHERE token_hash=$1`, HashToken(in.RefreshToken))
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------- internals ----------------

func (h *Handler) issueForUser(w http.ResponseWriter, r *http.Request, userID, app string) {
	ctx := r.Context()
	p, err := LoadPrincipal(ctx, h.DB, userID)
	if errors.Is(err, ErrExpired) {
		httpx.Error(w, http.StatusForbidden, "this restaurant's subscription has expired. Please contact support to renew")
		return
	}
	if errors.Is(err, ErrInactive) {
		httpx.Error(w, http.StatusForbidden, "this account is disabled, contact your manager")
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "server error")
		return
	}
	if msg := appMismatch(app, p.Perms); msg != "" {
		httpx.Error(w, http.StatusForbidden, msg)
		return
	}
	// network lock: POS staff may only sign in from their restaurant's own connection (see ipaccess.go)
	if h.IP != nil && !exemptFromIPLock(p.Perms) {
		ok, err := h.IP.AllowedForAny(ctx, p.Outlets, clientIP(r))
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "server error")
			return
		}
		if !ok {
			httpx.Error(w, http.StatusForbidden, msgWrongNetwork)
			return
		}
	}
	_, _ = h.DB.Exec(ctx, `UPDATE core.users SET last_login_at=now() WHERE id=$1::bigint`, userID)

	h.respond(w, ctx, "user", userID, app,
		Claims{Kind: KindUser, BrandID: p.BrandID, Role: p.Role},
		userInfo{ID: userID, Name: p.Name, Role: p.Role, BrandID: p.BrandID, Perms: p.Perms, Outlets: p.Outlets})
}

func (h *Handler) respond(w http.ResponseWriter, ctx context.Context, subjType, subjID, app string, c Claims, ui userInfo) {
	access, exp, err := h.Tokens.Issue(subjID, c)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "server error")
		return
	}
	refresh, hash, err := NewOpaqueToken()
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "server error")
		return
	}
	if _, err := h.DB.Exec(ctx,
		`INSERT INTO core.refresh_tokens (subject_type, subject_id, token_hash, expires_at, app) VALUES ($1,$2,$3,$4,NULLIF($5,''))`,
		subjType, subjID, hash, time.Now().Add(h.RefreshTTL), app); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "server error")
		return
	}
	httpx.JSON(w, http.StatusOK, tokenResponse{AccessToken: access, RefreshToken: refresh, ExpiresAt: exp, User: ui})
}

// ---------------- brute-force limiter (in-memory, per process) ----------------

type failLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string][]time.Time
}

func newFailLimiter(max int, window time.Duration) *failLimiter {
	return &failLimiter{max: max, window: window, hits: map[string][]time.Time{}}
}

func (l *failLimiter) prune(key string) {
	cut := time.Now().Add(-l.window)
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(l.hits, key)
		return
	}
	l.hits[key] = kept
}

func (l *failLimiter) blocked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.prune(key)
	return len(l.hits[key]) >= l.max
}
func (l *failLimiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.hits[key] = append(l.hits[key], time.Now())
}
func (l *failLimiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.hits, key)
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ---------------- which app a user may sign in to ----------------

func validApp(a string) bool { return a == "web" || a == "admin" || a == "pos" }

// appMismatch returns a friendly message when someone tries the wrong app, or "" when fine.
// web: the single restaurant app, any role that has a panel (the app picks the screens from the permissions).
// admin / pos: the older separate apps, still accepted for installed copies and saved sessions.
// admin: owner / manager (panel.admin).  pos: cashier / waiter / kitchen.
func appMismatch(app string, perms []string) string {
	has := func(p string) bool {
		for _, x := range perms {
			if x == p {
				return true
			}
		}
		return false
	}
	switch app {
	case "web":
		if !has("panel.admin") && !has("panel.pos") && !has("panel.waiter") && !has("panel.kitchen") {
			return "this account has no panel assigned. Ask your manager"
		}
	case "admin":
		if !has("panel.admin") {
			return "this account is for the POS app. Please sign in there"
		}
	case "pos":
		if has("panel.admin") {
			return "this account is for the Admin app. Please sign in there"
		}
		if !has("panel.pos") && !has("panel.waiter") && !has("panel.kitchen") {
			return "this account has no panel assigned. Ask your manager"
		}
	default:
		return "unknown app"
	}
	return ""
}
