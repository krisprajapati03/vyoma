// Package billing calculates Indian restaurant bills.
//
// GST is applied at BILL level (one rate for the whole bill), not per item.
// All amounts are integer paise. Rates are basis points (500 = 5%).
package billing

import "errors"

type TaxMode string

const (
	TaxRegularGST  TaxMode = "regular_gst"
	TaxComposition TaxMode = "composition"
	TaxNone        TaxMode = "no_tax"
)

type PriceMode string

const (
	PriceExclusive PriceMode = "exclusive" // menu price + GST on top
	PriceInclusive PriceMode = "inclusive" // menu price already contains GST
)

type DiscountType string

const (
	DiscountNone    DiscountType = ""
	DiscountPercent DiscountType = "percent" // Value in basis points (1000 = 10%)
	DiscountFlat    DiscountType = "flat"    // Value in paise
)

// Line is one order line. Amount = (unit price + modifiers) * qty, in paise.
// OutsideGST lines (alcohol, MRP goods) are added to the bill without GST.
type Line struct {
	Amount     int64
	OutsideGST bool
}

type Input struct {
	Lines           []Line
	TaxMode         TaxMode
	GSTRateBP       int
	PriceMode       PriceMode
	ServiceChargeBP int // 0 = no service charge
	DiscountType    DiscountType
	DiscountValue   int64
	// LoyaltyDiscount is paise taken off for redeemed points. It comes AFTER the normal discount, is shown on its own
	// line, and is shared between the GST part and the non-GST part like any discount.
	LoyaltyDiscount int64
}

type Result struct {
	DocumentType   string // tax_invoice | bill_of_supply
	Subtotal       int64
	DiscountAmount int64
	LoyaltyAmount  int64 // redeemed points, paise (not part of DiscountAmount)
	ServiceCharge  int64
	TaxableValue   int64 // value on which GST is charged (after discount, + service charge)
	CGST           int64
	SGST           int64
	NonGSTAmount   int64 // outside_gst items (after discount share)
	RoundOff       int64
	GrandTotal     int64 // payable, multiple of 100 paise
}

var ErrBadDiscount = errors.New("invalid discount")

// roundDiv returns a*b/c rounded half up for non-negative values.
func roundDiv(a, b, c int64) int64 {
	return (a*b + c/2) / c
}

// Calculate builds the bill. Order of operations:
//  1. subtotal  2. discount  3. service charge  4. GST (CGST+SGST)  5. round-off.
func Calculate(in Input) (Result, error) {
	var r Result

	var gstPart, nonGSTPart int64
	for _, l := range in.Lines {
		if l.Amount < 0 {
			return r, errors.New("negative line amount")
		}
		if l.OutsideGST {
			nonGSTPart += l.Amount
		} else {
			gstPart += l.Amount
		}
	}
	r.Subtotal = gstPart + nonGSTPart

	// ---- discount (pro-rata across GST part and non-GST part)
	switch in.DiscountType {
	case DiscountNone:
	case DiscountPercent:
		if in.DiscountValue < 0 || in.DiscountValue > 10000 {
			return r, ErrBadDiscount
		}
		r.DiscountAmount = roundDiv(r.Subtotal, in.DiscountValue, 10000)
	case DiscountFlat:
		if in.DiscountValue < 0 {
			return r, ErrBadDiscount
		}
		r.DiscountAmount = in.DiscountValue
		if r.DiscountAmount > r.Subtotal {
			r.DiscountAmount = r.Subtotal
		}
	default:
		return r, ErrBadDiscount
	}

	if in.LoyaltyDiscount < 0 || in.LoyaltyDiscount > r.Subtotal-r.DiscountAmount {
		return r, ErrBadDiscount
	}
	r.LoyaltyAmount = in.LoyaltyDiscount
	totalDisc := r.DiscountAmount + r.LoyaltyAmount

	var discGST, discNon int64
	if r.Subtotal > 0 {
		discGST = roundDiv(totalDisc, gstPart, r.Subtotal)
	}
	discNon = totalDisc - discGST
	netGST := gstPart - discGST
	r.NonGSTAmount = nonGSTPart - discNon

	// ---- tax handling
	chargeGST := in.TaxMode == TaxRegularGST && in.GSTRateBP > 0
	inclusive := chargeGST && in.PriceMode == PriceInclusive

	base := netGST // GST-able value before service charge, excluding tax
	if inclusive {
		base = roundDiv(netGST, 10000, int64(10000+in.GSTRateBP))
	}

	// service charge is on the GST-able part only, and is itself taxable
	if in.ServiceChargeBP > 0 {
		r.ServiceCharge = roundDiv(base, int64(in.ServiceChargeBP), 10000)
	}
	r.TaxableValue = base + r.ServiceCharge

	var tax int64
	if chargeGST {
		if inclusive && r.ServiceCharge == 0 {
			tax = netGST - base // keeps total equal to menu price, no drift
		} else {
			tax = roundDiv(r.TaxableValue, int64(in.GSTRateBP), 10000)
		}
		r.CGST = tax / 2
		r.SGST = tax - r.CGST
	}

	if in.TaxMode == TaxRegularGST {
		r.DocumentType = "tax_invoice"
	} else {
		r.DocumentType = "bill_of_supply"
	}

	// ---- round-off to nearest rupee
	total := r.TaxableValue + r.CGST + r.SGST + r.NonGSTAmount
	payable := (total + 50) / 100 * 100
	r.RoundOff = payable - total
	r.GrandTotal = payable
	return r, nil
}
