package auth

import (
	"reflect"
	"testing"
)

func TestStripBillResequencing(t *testing.T) {
	base := []string{"order.create", "bill.generate", "bill.delete", "bill.resequence", "report.view"}

	on := stripBillResequencing(append([]string(nil), base...), true)
	if !reflect.DeepEqual(on, base) {
		t.Errorf("on: got %v, want unchanged %v", on, base)
	}

	off := stripBillResequencing(append([]string(nil), base...), false)
	want := []string{"order.create", "bill.generate", "report.view"}
	if !reflect.DeepEqual(off, want) {
		t.Errorf("off: got %v, want %v", off, want)
	}

	// a role that never had these permissions in the first place is unaffected either way
	none := []string{"order.create", "report.view"}
	if got := stripBillResequencing(append([]string(nil), none...), false); !reflect.DeepEqual(got, none) {
		t.Errorf("none/off: got %v, want %v", got, none)
	}
	if got := stripBillResequencing(append([]string(nil), none...), true); !reflect.DeepEqual(got, none) {
		t.Errorf("none/on: got %v, want %v", got, none)
	}
}
