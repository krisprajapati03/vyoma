package catalog

import "testing"

func TestNormalizeCIDR(t *testing.T) {
	ok := map[string]string{
		"103.21.5.10":    "103.21.5.10/32",
		" 103.21.5.10 ":  "103.21.5.10/32",
		"103.21.5.77/24": "103.21.5.0/24",
		"2405:201::1":    "2405:201::1/128",
	}
	for in, want := range ok {
		got, msg := normalizeCIDR(in)
		if msg != "" || got != want {
			t.Errorf("%q: got %q (%s), want %q", in, got, msg, want)
		}
	}
	bad := []string{"", "abc", "999.1.1.1", "0.0.0.0/0", "10.0.0.0/8", "103.21.0.0/16", "127.0.0.1", "0.0.0.0", "169.254.1.1", "2405::/32"}
	for _, in := range bad {
		if got, msg := normalizeCIDR(in); msg == "" {
			t.Errorf("%q should be rejected, got %q", in, got)
		}
	}
}
