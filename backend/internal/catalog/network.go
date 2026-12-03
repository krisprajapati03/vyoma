package catalog

import (
	"net"
	"net/http"
	"strings"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
)

// Network lock for one outlet: POS staff (cashier, waiter, kitchen) can use the app only from the listed
// public IP addresses. Owner / manager are never blocked. The check itself lives in auth/ipaccess.go.

// WithIP gives the handler the shared cache so changes take effect immediately.
func (h *Handler) WithIP(ip *auth.IPAccess) *Handler { h.IP = ip; return h }

func (h *Handler) flushIP() {
	if h.IP != nil {
		h.IP.Flush()
	}
}

type ipRule struct {
	ID        string `json:"id"`
	CIDR      string `json:"cidr"`
	Label     string `json:"label"`
	CreatedAt string `json:"created_at"`
}

// NetworkInfo: the lock switch, the list, and the IP address THIS request comes from
// (so the owner can add the shop's connection with one tap while sitting in the shop).
func (h *Handler) NetworkInfo(w http.ResponseWriter, r *http.Request) {
	outlet := auth.OutletID(r.Context())
	var locked bool
	if err := h.DB.QueryRow(r.Context(), `SELECT ip_lock FROM core.outlets WHERE id=$1::bigint`, outlet).Scan(&locked); err != nil {
		httpx.Fail(w, err)
		return
	}
	rows, err := h.DB.Query(r.Context(),
		`SELECT id::text, cidr::text, COALESCE(label,''), to_char(created_at,'YYYY-MM-DD"T"HH24:MI:SSOF') FROM core.outlet_allowed_ips WHERE outlet_id=$1::bigint ORDER BY created_at`, outlet)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	list := []ipRule{}
	for rows.Next() {
		var x ipRule
		if err := rows.Scan(&x.ID, &x.CIDR, &x.Label, &x.CreatedAt); err != nil {
			httpx.Fail(w, err)
			return
		}
		x.CIDR = strings.TrimSuffix(strings.TrimSuffix(x.CIDR, "/32"), "/128") // show a single IP plainly
		list = append(list, x)
	}
	if err := rows.Err(); err != nil {
		httpx.Fail(w, err)
		return
	}
	myIP := auth.ClientIP(r)
	ip := net.ParseIP(myIP)
	httpx.JSON(w, http.StatusOK, map[string]any{
		"ip_lock": locked, "rules": list, "my_ip": myIP,
		// false = the server is looking at its own proxy, so the lock cannot work (shown as a warning in Admin)
		"my_ip_ok": ip != nil && !auth.IsInternalIP(ip),
		"seen":     map[string]string{"x_forwarded_for": r.Header.Get("X-Forwarded-For"), "x_real_ip": r.Header.Get("X-Real-IP")},
	})
}

// normalizeCIDR accepts "103.21.5.10" or "103.21.5.0/24" and returns the stored form.
func normalizeCIDR(s string) (string, string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", "enter an IP address"
	}
	var n *net.IPNet
	if strings.Contains(s, "/") {
		_, parsed, err := net.ParseCIDR(s)
		if err != nil {
			return "", "that is not a valid IP range (example: 103.21.5.0/24)"
		}
		n = parsed
	} else {
		ip := net.ParseIP(s)
		if ip == nil {
			return "", "that is not a valid IP address (example: 103.21.5.10)"
		}
		bits := 128
		if ip4 := ip.To4(); ip4 != nil {
			ip, bits = ip4, 32
		}
		n = &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)}
	}
	ones, bits := n.Mask.Size()
	switch {
	case auth.IsInternalIP(n.IP):
		return "", "that is a private (internal) address. Use the public IP of the restaurant's internet connection"
	case bits == 32 && ones < 24:
		return "", "range too wide: use /24 or smaller (a wide range lets strangers in)"
	case bits == 128 && ones < 64:
		return "", "range too wide: use /64 or smaller"
	}
	return n.String(), ""
}

type ipRuleIn struct {
	IP    string `json:"ip"`
	Label string `json:"label"`
}

func (h *Handler) AddIPRule(w http.ResponseWriter, r *http.Request) {
	var in ipRuleIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	cidr, msg := normalizeCIDR(in.IP)
	in.Label = strings.TrimSpace(in.Label)
	if msg == "" && len(in.Label) > 80 {
		msg = "name is too long"
	}
	if msg != "" {
		httpx.Error(w, http.StatusBadRequest, msg)
		return
	}
	c := auth.FromContext(r.Context())
	tag, err := h.DB.Exec(r.Context(), `
		INSERT INTO core.outlet_allowed_ips (outlet_id, cidr, label, created_by) VALUES ($1::bigint, $2::cidr, NULLIF($3,''), $4::bigint)
		ON CONFLICT (outlet_id, cidr) DO UPDATE SET label = COALESCE(NULLIF(EXCLUDED.label,''), outlet_allowed_ips.label)`,
		auth.OutletID(r.Context()), cidr, in.Label, c.Subject)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	_ = tag
	h.flushIP()
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) DeleteIPRule(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	outlet := auth.OutletID(r.Context())
	// never leave a locked outlet with an empty list: that would shut every cashier out
	var locked bool
	var n int
	if err := h.DB.QueryRow(r.Context(), `
		SELECT o.ip_lock, (SELECT count(*) FROM core.outlet_allowed_ips WHERE outlet_id=o.id) FROM core.outlets o WHERE o.id=$1::bigint`, outlet).Scan(&locked, &n); err != nil {
		httpx.Fail(w, err)
		return
	}
	if locked && n <= 1 {
		httpx.Error(w, http.StatusConflict, "turn the network lock off first, or add another IP before removing the last one")
		return
	}
	if _, err := h.DB.Exec(r.Context(), `DELETE FROM core.outlet_allowed_ips WHERE id=$1::bigint AND outlet_id=$2::bigint`, id, outlet); err != nil {
		httpx.Fail(w, err)
		return
	}
	h.flushIP()
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) SetIPLock(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	outlet := auth.OutletID(r.Context())
	if in.Enabled {
		if ip := net.ParseIP(auth.ClientIP(r)); ip == nil || auth.IsInternalIP(ip) {
			httpx.Error(w, http.StatusConflict, "the server cannot see your real internet address (it sees "+auth.ClientIP(r)+"), so the lock would not work. Fix CLIENT_IP_HEADER / CLIENT_IP_SKIP on the server first")
			return
		}
		var n int
		if err := h.DB.QueryRow(r.Context(), `SELECT count(*) FROM core.outlet_allowed_ips WHERE outlet_id=$1::bigint`, outlet).Scan(&n); err != nil {
			httpx.Fail(w, err)
			return
		}
		if n == 0 {
			httpx.Error(w, http.StatusBadRequest, "add at least one IP address first, otherwise nobody could sign in")
			return
		}
	}
	if _, err := h.DB.Exec(r.Context(), `UPDATE core.outlets SET ip_lock=$2 WHERE id=$1::bigint`, outlet, in.Enabled); err != nil {
		httpx.Fail(w, err)
		return
	}
	h.flushIP()
	w.WriteHeader(http.StatusNoContent)
}
