package main

import "testing"

func TestOriginAllowed(t *testing.T) {
	yes := []string{"https://galavpos.vercel.app", "http://localhost:5173", "http://127.0.0.1:5173", "https://pos.example.com"}
	no := []string{"", "http://evil.com", "ftp://x", "null", "http://localhost.evil.com"}
	for _, o := range yes {
		if !originAllowed(o) {
			t.Errorf("%q should be allowed", o)
		}
	}
	for _, o := range no {
		if originAllowed(o) {
			t.Errorf("%q should be refused", o)
		}
	}
}

func TestParseTarget(t *testing.T) {
	cases := []struct {
		in   string
		kind string
		addr string
		ok   bool
	}{
		{"tcp://192.168.1.50:9100", "tcp", "192.168.1.50:9100", true},
		{"tcp://192.168.1.50", "tcp", "192.168.1.50:9100", true},
		{"TCP://printer.lan", "tcp", "printer.lan:9100", true},
		{"EPSON TM-T82", "spooler", "EPSON TM-T82", true},
		{"  ", "", "", false},
		{"tcp://", "", "", false},
		{"tcp://a b", "", "", false},
	}
	for _, c := range cases {
		got, err := parseTarget(c.in)
		if (err == nil) != c.ok {
			t.Errorf("%q: err=%v", c.in, err)
			continue
		}
		if c.ok && (got.Kind != c.kind || got.Addr != c.addr) {
			t.Errorf("%q: got %+v", c.in, got)
		}
	}
}
