package auth

import (
	"context"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ---------------- who is calling (real client IP) ----------------

// ClientIPMiddleware sets r.RemoteAddr to the real client IP.
//
// header is the name of the header YOUR hosting proxy fills in (for example "X-Forwarded-For" on Vercel, Render
// or Fly). Leave it empty when the API is reached directly: then only the socket address is trusted.
// We never trust headers a caller could invent: from a comma list we take the LAST value, which is the one
// our own proxy appended.
//
// skip is how many of OUR OWN proxies sit after the one that records the caller. Example: browser -> Vercel -> Render:
// Vercel writes "client", Render appends Vercel's address, so the list is "client, vercel" and skip=1 picks "client".
func ClientIPMiddleware(header string, skip int) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if header != "" {
				if v := strings.TrimSpace(r.Header.Get(header)); v != "" {
					parts := strings.Split(v, ",")
					// our own infrastructure (Render's internal 10.x proxy etc.) is never the customer: drop those hops first
					for len(parts) > 1 {
						if ip := net.ParseIP(strings.TrimSpace(parts[len(parts)-1])); ip != nil && IsInternalIP(ip) {
							parts = parts[:len(parts)-1]
							continue
						}
						break
					}
					i := len(parts) - 1 - skip
					if i < 0 {
						i = 0
					}
					if ip := net.ParseIP(strings.TrimSpace(parts[i])); ip != nil {
						r.RemoteAddr = net.JoinHostPort(ip.String(), "0")
					}
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

var cgnat = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// IsInternalIP is true for addresses that can never be a restaurant's public internet address:
// private ranges (10.x, 172.16-31.x, 192.168.x), loopback, link-local and carrier-grade NAT.
// Seeing one means the server is looking at its own hosting proxy, not at the customer.
func IsInternalIP(ip net.IP) bool {
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || cgnat.Contains(ip)
}

// ClientIP is the caller's IP address (see ClientIPMiddleware).
func ClientIP(r *http.Request) string { return clientIP(r) }

// ---------------- the per-outlet allowlist ----------------

// IPAccess answers "may this address use this outlet?". Results are cached for a few seconds so every request
// does not hit the database.
type IPAccess struct {
	DB *pgxpool.Pool

	mu    sync.Mutex
	cache map[string]cachedRules
}

type cachedRules struct {
	locked bool
	nets   []*net.IPNet
	exp    time.Time
}

func NewIPAccess(db *pgxpool.Pool) *IPAccess {
	return &IPAccess{DB: db, cache: map[string]cachedRules{}}
}

// Flush forgets cached rules (call after the list or the switch changes).
func (a *IPAccess) Flush() {
	a.mu.Lock()
	a.cache = map[string]cachedRules{}
	a.mu.Unlock()
}

func (a *IPAccess) rules(ctx context.Context, outletID string) (cachedRules, error) {
	a.mu.Lock()
	if c, ok := a.cache[outletID]; ok && time.Now().Before(c.exp) {
		a.mu.Unlock()
		return c, nil
	}
	a.mu.Unlock()

	c := cachedRules{exp: time.Now().Add(10 * time.Second)}
	if err := a.DB.QueryRow(ctx, `SELECT ip_lock FROM core.outlets WHERE id=$1::bigint`, outletID).Scan(&c.locked); err != nil {
		return c, err
	}
	if c.locked {
		rows, err := a.DB.Query(ctx, `SELECT cidr::text FROM core.outlet_allowed_ips WHERE outlet_id=$1::bigint`, outletID)
		if err != nil {
			return c, err
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				return c, err
			}
			// an internal address in the list is a leftover of a wrong setup (it would let everybody in): ignore it
			if _, n, err := net.ParseCIDR(s); err == nil && !IsInternalIP(n.IP) {
				c.nets = append(c.nets, n)
			}
		}
		if err := rows.Err(); err != nil {
			return c, err
		}
	}
	a.mu.Lock()
	a.cache[outletID] = c
	a.mu.Unlock()
	return c, nil
}

// Allowed is true when the outlet has no lock, or ip is on its list. A locked outlet with an empty list
// allows nobody (the Admin app refuses to switch the lock on with an empty list, so this is only a safety net).
func (a *IPAccess) Allowed(ctx context.Context, outletID, ip string) (bool, error) {
	c, err := a.rules(ctx, outletID)
	if err != nil {
		return false, err
	}
	if !c.locked {
		return true, nil
	}
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return false, nil
	}
	for _, n := range c.nets {
		if n.Contains(parsed) {
			return true, nil
		}
	}
	return false, nil
}

// AllowedForAny is true when at least one of the outlets accepts ip (used at sign-in, before an outlet is chosen).
// A user with no outlet is not blocked here: they cannot do anything without an outlet anyway.
func (a *IPAccess) AllowedForAny(ctx context.Context, outletIDs []string, ip string) (bool, error) {
	if len(outletIDs) == 0 {
		return true, nil
	}
	for _, id := range outletIDs {
		ok, err := a.Allowed(ctx, id, ip)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

// exemptFromIPLock: owners and managers (Admin app) can always sign in, so they can repair the list.
func exemptFromIPLock(perms []string) bool {
	for _, p := range perms {
		if p == "panel.admin" {
			return true
		}
	}
	return false
}

const msgWrongNetwork = "you can only use this app from the restaurant's own internet connection (WiFi)"
