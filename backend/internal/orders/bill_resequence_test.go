package orders

import "testing"

func seqNo(n int) *int { return &n }

func TestPlanResequenceWorkedExample(t *testing.T) {
	// the spec's own example: bills 1..10 exist; the ones behind 4, 6 and 8 were deleted (so they
	// never reach liveBills at all), leaving 7 live bills that must become a gap-free 1..7
	live := []seqBillRow{
		{ID: "b1", OldSeqNo: seqNo(1)}, {ID: "b2", OldSeqNo: seqNo(2)}, {ID: "b3", OldSeqNo: seqNo(3)},
		{ID: "b5", OldSeqNo: seqNo(5)}, {ID: "b7", OldSeqNo: seqNo(7)}, {ID: "b9", OldSeqNo: seqNo(9)},
		{ID: "b10", OldSeqNo: seqNo(10)},
	}
	plan := planResequence(live)
	if len(plan) != 7 {
		t.Fatalf("got %d entries, want 7", len(plan))
	}
	wantNew := []int{1, 2, 3, 4, 5, 6, 7}
	wantChanged := []bool{false, false, false, true, true, true, true}
	for i, p := range plan {
		if p.NewSeqNo != wantNew[i] {
			t.Errorf("entry %d (%s): new_seq_no=%d want %d", i, p.BillID, p.NewSeqNo, wantNew[i])
		}
		if p.Changed != wantChanged[i] {
			t.Errorf("entry %d (%s): changed=%v want %v", i, p.BillID, p.Changed, wantChanged[i])
		}
	}
}

func TestPlanResequenceIdempotent(t *testing.T) {
	live := []seqBillRow{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	first := planResequence(live)

	// feed the plan's own output back in as if it were freshly read from the database
	second := make([]seqBillRow, len(first))
	for i, p := range first {
		n := p.NewSeqNo
		second[i] = seqBillRow{ID: p.BillID, OldSeqNo: &n}
	}
	again := planResequence(second)
	for i, p := range again {
		if p.Changed {
			t.Errorf("second run: entry %d (%s) changed, want stable", i, p.BillID)
		}
		if p.NewSeqNo != first[i].NewSeqNo {
			t.Errorf("second run: entry %d (%s) new_seq_no=%d want %d", i, p.BillID, p.NewSeqNo, first[i].NewSeqNo)
		}
	}
}

func TestPlanResequenceNoDuplicatesOrGaps(t *testing.T) {
	live := []seqBillRow{{ID: "a", OldSeqNo: seqNo(20)}, {ID: "b", OldSeqNo: seqNo(3)}, {ID: "c"}, {ID: "d", OldSeqNo: seqNo(3)}}
	plan := planResequence(live)
	seen := map[int]bool{}
	for i, p := range plan {
		want := i + 1
		if p.NewSeqNo != want {
			t.Errorf("entry %d: new_seq_no=%d want %d (no gaps)", i, p.NewSeqNo, want)
		}
		if seen[p.NewSeqNo] {
			t.Errorf("duplicate new_seq_no=%d", p.NewSeqNo)
		}
		seen[p.NewSeqNo] = true
	}
}

func TestPlanResequenceEmpty(t *testing.T) {
	if plan := planResequence(nil); len(plan) != 0 {
		t.Errorf("got %d entries for no bills, want 0", len(plan))
	}
}

func TestPlanResequenceNilOldSeqNo(t *testing.T) {
	// a bill made before the feature was ever turned on has no bill_seq_no yet
	plan := planResequence([]seqBillRow{{ID: "only"}})
	if len(plan) != 1 || plan[0].NewSeqNo != 1 || !plan[0].Changed {
		t.Errorf("got %+v, want new_seq_no=1, changed=true", plan)
	}
}
