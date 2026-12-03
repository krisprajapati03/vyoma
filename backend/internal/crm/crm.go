// Package crm is the control center of our own company: leads, onboarding of restaurants, plans,
// subscriptions, manual billing, support tickets and the CRM team. It has its own RBAC (perms.go).
package crm

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Handler struct {
	DB *pgxpool.Pool

	mu    sync.Mutex
	cache map[string]cachedActor
}

func New(db *pgxpool.Pool) *Handler { return &Handler{DB: db, cache: map[string]cachedActor{}} }

// querier is satisfied by both the pool and a transaction.
type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Actor is the signed-in CRM user, re-read from the database (cached ~5s) so a disabled user
// or a changed role takes effect almost immediately.
type Actor struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

type cachedActor struct {
	a   *Actor
	exp time.Time
}

type actorKey struct{}

func actorOf(r *http.Request) *Actor {
	a, _ := r.Context().Value(actorKey{}).(*Actor)
	return a
}

func (h *Handler) loadActor(ctx context.Context, id string) (*Actor, bool) {
	h.mu.Lock()
	if c, ok := h.cache[id]; ok && time.Now().Before(c.exp) {
		h.mu.Unlock()
		return c.a, true
	}
	h.mu.Unlock()
	a := &Actor{ID: id}
	err := h.DB.QueryRow(ctx, `SELECT name, role FROM crm.users WHERE id=$1::bigint AND is_active`, id).Scan(&a.Name, &a.Role)
	if err != nil {
		return nil, false
	}
	h.mu.Lock()
	h.cache[id] = cachedActor{a: a, exp: time.Now().Add(5 * time.Second)}
	h.mu.Unlock()
	return a, true
}

func (h *Handler) flushCache() {
	h.mu.Lock()
	h.cache = map[string]cachedActor{}
	h.mu.Unlock()
}

// Require lets a request through only when the CRM user's CURRENT role (from the database) holds
// at least one of the permissions. With no permissions it only checks that the user is active.
func (h *Handler) Require(perms ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c := auth.FromContext(r.Context())
			if c == nil || c.Kind != auth.KindCRM {
				httpx.Error(w, http.StatusUnauthorized, "invalid token")
				return
			}
			a, ok := h.loadActor(r.Context(), c.Subject)
			if !ok {
				httpx.Error(w, http.StatusUnauthorized, "account disabled")
				return
			}
			if len(perms) > 0 {
				allowed := false
				for _, p := range perms {
					if Can(a.Role, p) {
						allowed = true
						break
					}
				}
				if !allowed {
					httpx.Error(w, http.StatusForbidden, "you do not have permission")
					return
				}
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), actorKey{}, a)))
		})
	}
}

// Access returns who I am and what I may do (the app hides menu items from this).
func (h *Handler) Access(w http.ResponseWriter, r *http.Request) {
	a := actorOf(r)
	httpx.JSON(w, http.StatusOK, map[string]any{"id": a.ID, "name": a.Name, "role": a.Role, "perms": PermsFor(a.Role)})
}

// ---------------- audit ----------------

func audit(ctx context.Context, q querier, actor, action, entity, entityID string, meta any) error {
	var mj []byte
	if meta != nil {
		mj, _ = json.Marshal(meta)
	}
	var uid any
	if actor != "" {
		uid = actor
	}
	var m any
	if mj != nil {
		m = string(mj)
	}
	_, err := q.Exec(ctx, `INSERT INTO crm.audit_logs (crm_user_id, action, entity, entity_id, meta) VALUES ($1::bigint,$2,$3,$4,$5::jsonb)`,
		uid, action, entity, entityID, m)
	return err
}

// auditNow is for single-statement mutations outside a transaction (a failure is logged, not fatal).
func (h *Handler) auditNow(r *http.Request, action, entity, entityID string, meta any) {
	if err := audit(r.Context(), h.DB, actorOf(r).ID, action, entity, entityID, meta); err != nil {
		log.Printf("crm audit: %v", err)
	}
}

// ---------------- validation helpers ----------------

var (
	emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	phoneRe = regexp.MustCompile(`^[0-9+\-\s]{7,15}$`)
	codeRe  = regexp.MustCompile(`^[A-Z0-9]{2,8}$`)
	stateRe = regexp.MustCompile(`^[0-9]{2}$`)
)

func bad(w http.ResponseWriter, msg string) { httpx.Error(w, http.StatusBadRequest, msg) }

func conflict(w http.ResponseWriter, msg string) { httpx.Error(w, http.StatusConflict, msg) }

func clean(s string) string { return strings.TrimSpace(s) }

// tooLong reports whether the string is longer than n characters.
func tooLong(s string, n int) bool { return len([]rune(s)) > n }

func oneOf(v string, list ...string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// pageParams reads limit/offset from the query string.
func pageParams(r *http.Request, def, max int) (int, int) {
	limit, offset := def, 0
	if v := r.URL.Query().Get("limit"); v != "" {
		if n := atoi(v); n > 0 {
			limit = n
		}
	}
	if limit > max {
		limit = max
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		if n := atoi(v); n > 0 {
			offset = n
		}
	}
	return limit, offset
}
