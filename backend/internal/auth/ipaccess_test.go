package auth

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientIPMiddleware(t *testing.T) {
	get := func(header string, skip int, set string) string {
		var got string
		h := ClientIPMiddleware(header, skip)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = clientIP(r) }))
		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = "10.0.0.9:5555"
		if set != "" {
			req.Header.Set("X-Forwarded-For", set)
		}
		h.ServeHTTP(httptest.NewRecorder(), req)
		return got
	}
	// no trusted header configured: a caller cannot invent its address
	if g := get("", 0, "1.2.3.4"); g != "10.0.0.9" {
		t.Fatalf("untrusted header was used: %s", g)
	}
	// behind our proxy: the LAST value is the one the proxy appended; an invented first value is ignored
	if g := get("X-Forwarded-For", 0, "9.9.9.9, 103.21.5.10"); g != "103.21.5.10" {
		t.Fatalf("want last hop, got %s", g)
	}
	// garbage header falls back to the socket address
	if g := get("X-Forwarded-For", 0, "not-an-ip"); g != "10.0.0.9" {
		t.Fatalf("garbage header: %s", g)
	}
}

func TestAllowedMatching(t *testing.T) {
	_, n24, _ := net.ParseCIDR("103.21.5.0/24")
	_, n1, _ := net.ParseCIDR("49.36.1.7/32")
	a := &IPAccess{cache: map[string]cachedRules{
		"locked": {locked: true, nets: []*net.IPNet{n24, n1}, exp: farFuture()},
		"open":   {locked: false, exp: farFuture()},
		"empty":  {locked: true, exp: farFuture()},
	}}
	cases := []struct {
		outlet, ip string
		want       bool
	}{
		{"locked", "103.21.5.200", true},
		{"locked", "49.36.1.7", true},
		{"locked", "49.36.1.8", false},
		{"locked", "8.8.8.8", false},
		{"locked", "garbage", false},
		{"open", "8.8.8.8", true},
		{"empty", "103.21.5.200", false}, // locked + empty list allows nobody
	}
	for _, c := range cases {
		got, err := a.Allowed(context.Background(), c.outlet, c.ip)
		if err != nil || got != c.want {
			t.Errorf("%s %s: got %v err %v, want %v", c.outlet, c.ip, got, err, c.want)
		}
	}
	// at sign-in one matching outlet is enough; no outlets = not blocked here
	if ok, _ := a.AllowedForAny(context.Background(), []string{"locked", "open"}, "8.8.8.8"); !ok {
		t.Error("an unlocked outlet should let sign-in through")
	}
	if ok, _ := a.AllowedForAny(context.Background(), []string{"locked"}, "8.8.8.8"); ok {
		t.Error("wrong network must be refused")
	}
	if ok, _ := a.AllowedForAny(context.Background(), nil, "8.8.8.8"); !ok {
		t.Error("no outlets: nothing to lock")
	}
}

func TestExemptFromIPLock(t *testing.T) {
	if !exemptFromIPLock([]string{"menu.manage", "panel.admin"}) {
		t.Error("admin panel users must be exempt")
	}
	if exemptFromIPLock([]string{"panel.pos", "order.create"}) {
		t.Error("cashier must not be exempt")
	}
}

func TestClientIPSkip(t *testing.T) {
	var got string
	h := ClientIPMiddleware("X-Forwarded-For", 1)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = clientIP(r) }))
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "10.0.0.9:5555"
	req.Header.Set("X-Forwarded-For", "103.21.5.10, 76.76.21.21") // client, then Vercel appended by Render
	h.ServeHTTP(httptest.NewRecorder(), req)
	if got != "103.21.5.10" {
		t.Fatalf("skip=1 should pick the client, got %s", got)
	}
}

func TestInternalIP(t *testing.T) {
	for _, s := range []string{"10.201.5.3", "172.20.1.1", "192.168.1.5", "127.0.0.1", "::1", "169.254.1.1", "100.64.0.9", "fd00::1"} {
		if !IsInternalIP(net.ParseIP(s)) {
			t.Errorf("%s should be internal", s)
		}
	}
	for _, s := range []string{"103.21.5.10", "49.36.1.7", "76.76.21.21", "2406:da18::1"} {
		if IsInternalIP(net.ParseIP(s)) {
			t.Errorf("%s is public", s)
		}
	}
}

// Render adds its own internal hop at the end of X-Forwarded-For: it must not be mistaken for the customer.
func TestClientIPIgnoresInternalHops(t *testing.T) {
	run := func(skip int, xff string) string {
		var got string
		h := ClientIPMiddleware("X-Forwarded-For", skip)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = clientIP(r) }))
		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = "10.0.0.9:5555"
		req.Header.Set("X-Forwarded-For", xff)
		h.ServeHTTP(httptest.NewRecorder(), req)
		return got
	}
	if g := run(0, "103.21.5.10, 10.201.4.7"); g != "103.21.5.10" {
		t.Errorf("internal hop was used: %s", g)
	}
	if g := run(1, "103.21.5.10, 76.76.21.21, 10.201.4.7"); g != "103.21.5.10" {
		t.Errorf("skip=1 with an internal hop: %s", g)
	}
}

// A private address left in the list by a wrong setup must not let everybody in.
func TestInternalRuleIgnored(t *testing.T) {
	a := &IPAccess{cache: map[string]cachedRules{}}
	_, bad, _ := net.ParseCIDR("10.201.4.7/32")
	if IsInternalIP(bad.IP) == false {
		t.Fatal("setup")
	}
	a.cache["o"] = cachedRules{locked: true, nets: nil, exp: farFuture()} // what rules() builds after dropping the bad rule
	if ok, _ := a.Allowed(context.Background(), "o", "10.201.4.7"); ok {
		t.Error("an internal address must not pass a locked outlet")
	}
}
