package reports

import (
	"net/http/httptest"
	"testing"
)

func TestParseRange(t *testing.T) {
	cases := []struct {
		q  string
		ok bool
	}{
		{"from=2026-10-01&to=2026-10-03", true},
		{"from=2026-10-03&to=2026-10-01", false},
		{"from=abc&to=2026-10-01", false},
		{"from=2026-10-01&to=2026-13-40", false},
		{"from=2025-01-01&to=2025-12-31", true},  // 365 days
		{"from=2024-01-01&to=2024-12-31", true},  // 366 days (leap year)
		{"from=2024-01-01&to=2025-01-01", false}, // 367 days
		{"", true},
	}
	for _, c := range cases {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/reports/x?"+c.q, nil)
		if _, ok := parseRange(w, r); ok != c.ok {
			t.Errorf("%q: ok=%v want %v", c.q, ok, c.ok)
		}
	}
}

func TestPreviousAndMoney(t *testing.T) {
	w := httptest.NewRecorder()
	d, _ := parseRange(w, httptest.NewRequest("GET", "/x?from=2026-10-01&to=2026-10-03", nil))
	p := d.previous()
	if p.FromS() != "2026-09-28" || p.ToS() != "2026-09-30" || d.Days() != 3 {
		t.Errorf("previous = %s..%s", p.FromS(), p.ToS())
	}
	if rs(-1205) != "-12.05" || rs(5) != "0.05" || rs(100000) != "1000.00" {
		t.Error("rs formatting")
	}
	if txt("=SUM(A1)") != "'=SUM(A1)" || txt("Dal") != "Dal" {
		t.Error("txt")
	}
	if v := pctChange(503800, 26300); v == nil || *v != 1815.59 {
		t.Errorf("pct = %v", v)
	}
	if pctChange(5, 0) != nil {
		t.Error("pct with zero previous must be nil")
	}
}
