package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Principal is the live truth about a staff member, read from the database.
type Principal struct {
	UserID  string
	Name    string
	BrandID string
	Role    string
	RoleID  string
	Perms   []string
	Outlets []string
}

var (
	ErrInactive = errors.New("account disabled")
	ErrExpired  = errors.New("subscription expired")
)

// LoadPrincipal reads role, permissions and outlets. It fails when the user,
// or the brand, is inactive.
func LoadPrincipal(ctx context.Context, db *pgxpool.Pool, userID string) (*Principal, error) {
	p := &Principal{UserID: userID}
	var brandActive bool
	err := db.QueryRow(ctx, `
		SELECT u.name, r.code, r.id::text, u.brand_id::text, b.is_active
		FROM core.users u JOIN core.roles r ON r.id=u.role_id JOIN core.brands b ON b.id=u.brand_id
		WHERE u.id=$1::bigint AND u.is_active`, userID).Scan(&p.Name, &p.Role, &p.RoleID, &p.BrandID, &brandActive)
	if err != nil || !brandActive {
		return nil, ErrInactive
	}
	// the restaurant must have a valid subscription (a small grace period applies). No subscription at all = local development.
	var subs, valid int
	if err := db.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE status IN ('trial','active') AND ends_at > now() - make_interval(days => $2))
		FROM crm.subscriptions WHERE brand_id=$1::bigint`, p.BrandID, graceDays).Scan(&subs, &valid); err != nil {
		return nil, err
	}
	if subs > 0 && valid == 0 {
		return nil, ErrExpired
	}
	if p.Perms, err = collect(ctx, db, `SELECT permission_code FROM core.role_permissions WHERE role_id=$1::bigint`, p.RoleID); err != nil {
		return nil, err
	}
	// the plan decides which modules exist for this restaurant (a database hiccup never locks anyone out)
	if feats, ferr := loadFeatures(ctx, db, p.BrandID); ferr == nil {
		p.Perms = stripOffModules(p.Perms, feats)
	}
	// bill deletion / resequencing is a separate per-restaurant admin switch, off unless a CRM admin set it
	p.Perms = stripBillResequencing(p.Perms, BillResequencingOn(ctx, db, p.BrandID))
	// Owners see every outlet of the brand; everyone else only what is assigned.
	if p.Role == "owner" {
		p.Outlets, err = collect(ctx, db, `SELECT id::text FROM core.outlets WHERE brand_id=$1::bigint AND status NOT IN ('closed','suspended') ORDER BY name`, p.BrandID)
	} else {
		p.Outlets, err = collect(ctx, db, `
			SELECT o.id::text FROM core.user_outlets uo JOIN core.outlets o ON o.id=uo.outlet_id
			WHERE uo.user_id=$1::bigint AND o.status NOT IN ('closed','suspended') ORDER BY o.name`, userID)
	}
	return p, err
}

func collect(ctx context.Context, db *pgxpool.Pool, sql, arg string) ([]string, error) {
	rows, err := db.Query(ctx, sql, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// Guard authenticates POS staff on every request and re-reads their permissions
// from the database (cached ~5s), so removing a permission or disabling a user
// works almost immediately instead of waiting for the token to expire.
type Guard struct {
	DB     *pgxpool.Pool
	Tokens *Tokens
	IP     *IPAccess // per-outlet network lock (nil = no lock)

	mu    sync.Mutex
	cache map[string]cachedP
}

type cachedP struct {
	p   *Principal
	exp time.Time
}

func NewGuard(db *pgxpool.Pool, t *Tokens, ip *IPAccess) *Guard {
	return &Guard{DB: db, Tokens: t, IP: ip, cache: map[string]cachedP{}}
}

// Flush forgets cached permissions (call after changing roles or users).
func (g *Guard) Flush() {
	g.mu.Lock()
	g.cache = map[string]cachedP{}
	g.mu.Unlock()
}

func (g *Guard) principal(ctx context.Context, userID string) (*Principal, error) {
	g.mu.Lock()
	if c, ok := g.cache[userID]; ok && time.Now().Before(c.exp) {
		g.mu.Unlock()
		return c.p, nil
	}
	g.mu.Unlock()

	p, err := LoadPrincipal(ctx, g.DB, userID)
	if err != nil {
		return nil, err
	}
	g.mu.Lock()
	g.cache[userID] = cachedP{p: p, exp: time.Now().Add(5 * time.Second)}
	g.mu.Unlock()
	return p, nil
}

// RequireUser: valid token AND an active user. Claims are refreshed from the database.
func (g *Guard) RequireUser() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !ok || raw == "" {
				httpx.Error(w, http.StatusUnauthorized, "missing token")
				return
			}
			c, err := g.Tokens.Parse(raw)
			if err != nil || c.Kind != KindUser {
				httpx.Error(w, http.StatusUnauthorized, "invalid token")
				return
			}
			p, err := g.principal(r.Context(), c.Subject)
			if errors.Is(err, ErrExpired) {
				httpx.Error(w, http.StatusPaymentRequired, "your subscription has expired. Please contact support to renew")
				return
			}
			if err != nil {
				httpx.Error(w, http.StatusUnauthorized, "account disabled")
				return
			}
			c.BrandID, c.Role, c.Perms, c.OutletIDs = p.BrandID, p.Role, p.Perms, p.Outlets
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, c)))
		})
	}
}

type outletKey struct{}

// OutletID returns the outlet chosen for this request (set by Outlet()).
func OutletID(ctx context.Context) string {
	s, _ := ctx.Value(outletKey{}).(string)
	return s
}

// Outlet picks the working outlet from the X-Outlet-ID header and checks the user
// really belongs to it. With a single outlet the header is optional.
//
// It also enforces the outlet's network lock: when the outlet allows only certain IP addresses, POS staff
// (everyone except owner/manager) are refused from any other address, on every request.
func (g *Guard) Outlet() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c := FromContext(r.Context())
			id := r.Header.Get("X-Outlet-ID")
			if id == "" && len(c.OutletIDs) == 1 {
				id = c.OutletIDs[0]
			}
			if id == "" {
				httpx.Error(w, http.StatusBadRequest, "select an outlet first")
				return
			}
			for _, o := range c.OutletIDs {
				if o == id {
					if g.IP != nil && !exemptFromIPLock(c.Perms) {
						ok, err := g.IP.Allowed(r.Context(), id, clientIP(r))
						if err != nil {
							httpx.Error(w, http.StatusInternalServerError, "server error")
							return
						}
						if !ok {
							httpx.Error(w, http.StatusForbidden, msgWrongNetwork)
							return
						}
					}
					next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), outletKey{}, id)))
					return
				}
			}
			httpx.Error(w, http.StatusForbidden, "you cannot access this outlet")
		})
	}
}

// AnyPerm allows a user holding at least one of the permissions.
func AnyPerm(codes ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if c := FromContext(r.Context()); c != nil {
				for _, code := range codes {
					if c.Has(code) {
						next.ServeHTTP(w, r)
						return
					}
				}
			}
			httpx.Error(w, http.StatusForbidden, "you do not have permission")
		})
	}
}
