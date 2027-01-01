package crm

import (
	"testing"
	"time"
)

func TestPerms(t *testing.T) {
	cases := []struct {
		role, perm string
		want       bool
	}{
		{"super_admin", "team.manage", true},
		{"super_admin", "nonsense", false},
		{"super_admin", "brands.bill_resequencing", true},
		{"sales", "leads.write", true},
		{"sales", "subscriptions.trial", true},
		{"sales", "subscriptions.write", false},
		{"sales", "invoices.view", false},
		{"sales", "brands.bill_resequencing", false}, // sales may edit a brand, but never this switch
		{"support", "users.reset", true},
		{"support", "subscriptions.extend", true},
		{"support", "leads.view", false},
		{"support", "payments.write", false},
		{"support", "brands.bill_resequencing", false},
		{"finance", "payments.write", true},
		{"finance", "plans.write", false},
		{"finance", "tickets.view", false},
		{"finance", "brands.bill_resequencing", false},
		{"unknown", "dashboard.view", false},
	}
	for _, c := range cases {
		if got := Can(c.role, c.perm); got != c.want {
			t.Errorf("Can(%s,%s)=%v want %v", c.role, c.perm, got, c.want)
		}
	}
	// every permission a role holds must be a known permission
	known := map[string]bool{}
	for _, p := range allPerms {
		known[p] = true
	}
	for role, ps := range rolePerms {
		for _, p := range ps {
			if !known[p] {
				t.Errorf("%s holds unknown permission %s", role, p)
			}
		}
	}
}

func TestGST(t *testing.T) {
	if got := gstOf(49900, 1800); got != 8982 {
		t.Errorf("gst of 499.00 = %d", got)
	}
	if got := gstOf(1, 1800); got != 0 {
		t.Errorf("gst of 1 paisa = %d", got)
	}
	if got := gstOf(3, 1800); got != 1 {
		t.Errorf("gst of 3 paise = %d", got)
	}
}

func TestFinancialYear(t *testing.T) {
	d := func(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 12, 0, 0, 0, ist) }
	if got := financialYear(d(2025, time.April, 1)); got != "25-26" {
		t.Errorf("got %s", got)
	}
	if got := financialYear(d(2026, time.March, 31)); got != "25-26" {
		t.Errorf("got %s", got)
	}
	if got := financialYear(d(2026, time.April, 1)); got != "26-27" {
		t.Errorf("got %s", got)
	}
}

func TestTempPassword(t *testing.T) {
	for i := 0; i < 50; i++ {
		p := tempPassword()
		if len(p) != 14 {
			t.Fatalf("len %d", len(p))
		}
		var u, l, d, s bool
		for _, c := range p {
			switch {
			case c >= 'A' && c <= 'Z':
				u = true
			case c >= 'a' && c <= 'z':
				l = true
			case c >= '0' && c <= '9':
				d = true
			default:
				s = true
			}
		}
		if !(u && l && d && s) {
			t.Fatalf("weak password %s", p)
		}
	}
}

func TestAddCycle(t *testing.T) {
	b := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	if got := addCycle(b, "yearly"); got.Year() != 2027 {
		t.Errorf("yearly %v", got)
	}
	if got := addCycle(b, "monthly"); got.Month() != time.March {
		t.Errorf("monthly %v", got) // Go normalizes Feb 31
	}
}
