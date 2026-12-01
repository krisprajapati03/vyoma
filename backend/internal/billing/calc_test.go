package billing

import "testing"

func TestExclusiveGST5(t *testing.T) {
	// 2 items: 250.00 + 130.00 = 380.00; GST 5% = 19.00 (CGST 9.50 + SGST 9.50); total 399.00
	r, err := Calculate(Input{
		Lines:     []Line{{Amount: 25000}, {Amount: 13000}},
		TaxMode:   TaxRegularGST,
		GSTRateBP: 500,
		PriceMode: PriceExclusive,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := Result{DocumentType: "tax_invoice", Subtotal: 38000, TaxableValue: 38000, CGST: 950, SGST: 950, GrandTotal: 39900}
	if r != want {
		t.Fatalf("got %+v want %+v", r, want)
	}
}

func TestDiscountBeforeTax(t *testing.T) {
	// 1000.00 less 10% = 900.00 ; GST 5% = 45.00 ; total 945.00
	r, _ := Calculate(Input{
		Lines: []Line{{Amount: 100000}}, TaxMode: TaxRegularGST, GSTRateBP: 500, PriceMode: PriceExclusive,
		DiscountType: DiscountPercent, DiscountValue: 1000,
	})
	if r.DiscountAmount != 10000 || r.TaxableValue != 90000 || r.CGST+r.SGST != 4500 || r.GrandTotal != 94500 {
		t.Fatalf("unexpected %+v", r)
	}
}

func TestInclusiveKeepsMenuTotal(t *testing.T) {
	// Menu says 105.00 and it already contains 5% GST: taxable 100.00, tax 5.00, total 105.00
	r, _ := Calculate(Input{
		Lines: []Line{{Amount: 10500}}, TaxMode: TaxRegularGST, GSTRateBP: 500, PriceMode: PriceInclusive,
	})
	if r.TaxableValue != 10000 || r.CGST+r.SGST != 500 || r.GrandTotal != 10500 || r.RoundOff != 0 {
		t.Fatalf("unexpected %+v", r)
	}
}

func TestServiceChargeIsTaxed(t *testing.T) {
	// 1000.00 + 10% service = 1100.00 taxable ; GST 5% = 55.00 ; total 1155.00
	r, _ := Calculate(Input{
		Lines: []Line{{Amount: 100000}}, TaxMode: TaxRegularGST, GSTRateBP: 500, PriceMode: PriceExclusive,
		ServiceChargeBP: 1000,
	})
	if r.ServiceCharge != 10000 || r.TaxableValue != 110000 || r.CGST+r.SGST != 5500 || r.GrandTotal != 115500 {
		t.Fatalf("unexpected %+v", r)
	}
}

func TestCompositionBillOfSupply(t *testing.T) {
	r, _ := Calculate(Input{Lines: []Line{{Amount: 25050}}, TaxMode: TaxComposition, GSTRateBP: 500, PriceMode: PriceExclusive})
	if r.DocumentType != "bill_of_supply" || r.CGST != 0 || r.SGST != 0 {
		t.Fatalf("unexpected %+v", r)
	}
	// 250.50 rounds to 251.00, round-off +0.50
	if r.GrandTotal != 25100 || r.RoundOff != 50 {
		t.Fatalf("round off wrong %+v", r)
	}
}

func TestOutsideGSTItemsNotTaxed(t *testing.T) {
	// food 200.00 taxed 5% (10.00), water bottle 20.00 untaxed => 230.00
	r, _ := Calculate(Input{
		Lines:   []Line{{Amount: 20000}, {Amount: 2000, OutsideGST: true}},
		TaxMode: TaxRegularGST, GSTRateBP: 500, PriceMode: PriceExclusive,
	})
	if r.TaxableValue != 20000 || r.NonGSTAmount != 2000 || r.CGST+r.SGST != 1000 || r.GrandTotal != 23000 {
		t.Fatalf("unexpected %+v", r)
	}
}

func TestOddPaiseTaxSplitsWithoutLoss(t *testing.T) {
	// tax 5% of 10.10 = 0.505 -> rounds to 0.51 ; CGST 0.25 + SGST 0.26 = 0.51
	r, _ := Calculate(Input{Lines: []Line{{Amount: 1010}}, TaxMode: TaxRegularGST, GSTRateBP: 500, PriceMode: PriceExclusive})
	if r.CGST+r.SGST != 51 || r.SGST-r.CGST != 1 {
		t.Fatalf("unexpected %+v", r)
	}
}

func TestFlatDiscountCappedAndBadDiscount(t *testing.T) {
	r, _ := Calculate(Input{Lines: []Line{{Amount: 5000}}, TaxMode: TaxRegularGST, GSTRateBP: 500,
		PriceMode: PriceExclusive, DiscountType: DiscountFlat, DiscountValue: 999999})
	if r.DiscountAmount != 5000 || r.GrandTotal != 0 {
		t.Fatalf("unexpected %+v", r)
	}
	if _, err := Calculate(Input{Lines: []Line{{Amount: 5000}}, DiscountType: DiscountPercent, DiscountValue: 20000}); err == nil {
		t.Fatal("expected error for >100% discount")
	}
}

func TestLoyaltyDiscountIsSeparateAndTaxedAfterDiscount(t *testing.T) {
	// 1000.00 less 10% = 100.00 discount, then 50.00 from points: taxable 850.00, GST 5% = 42.50, total 892.50 -> 893.00
	r, err := Calculate(Input{
		Lines: []Line{{Amount: 100000}}, TaxMode: TaxRegularGST, GSTRateBP: 500, PriceMode: PriceExclusive,
		DiscountType: DiscountPercent, DiscountValue: 1000, LoyaltyDiscount: 5000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if r.DiscountAmount != 10000 || r.LoyaltyAmount != 5000 || r.TaxableValue != 85000 || r.CGST+r.SGST != 4250 || r.GrandTotal != 89300 {
		t.Fatalf("unexpected %+v", r)
	}
}

func TestLoyaltyCannotExceedBill(t *testing.T) {
	_, err := Calculate(Input{Lines: []Line{{Amount: 10000}}, TaxMode: TaxNone, LoyaltyDiscount: 10001})
	if err != ErrBadDiscount {
		t.Fatalf("want ErrBadDiscount, got %v", err)
	}
}
