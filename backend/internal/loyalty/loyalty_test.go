package loyalty

import "testing"

func TestNormalizePhone(t *testing.T) {
	good := map[string]string{
		"9876500001": "9876500001", "+91 98765-00001": "9876500001", "098765 00001": "9876500001", "919876500001": "9876500001",
	}
	for in, want := range good {
		if got, ok := NormalizePhone(in); !ok || got != want {
			t.Errorf("%q: got %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "12345", "5876500001", "98765000011", "abcdefghij"} {
		if _, ok := NormalizePhone(in); ok {
			t.Errorf("%q should be refused", in)
		}
	}
}

func TestPointsFor(t *testing.T) {
	// 5 points per 100 rupees: Rs 389 -> 19 points (rounded down), Rs 99.99 -> 4
	if got := PointsFor(38900, 5); got != 19 {
		t.Fatalf("got %d", got)
	}
	if got := PointsFor(9999, 5); got != 4 {
		t.Fatalf("got %d", got)
	}
}
