package hr

// Payroll rules (shown to the owner on the Payroll screen):
//
//   - present = 1 day, half_day = 0.5 day, absent = 0, not marked = 0 (unpaid, shown as a warning).
//   - leave is PAID for monthly staff (counts as 1 day) and UNPAID for daily-wage staff.
//   - monthly: base pay = monthly salary x payable days / days in the month (never more than the salary).
//   - daily:   base pay = daily rate x payable days.
//   - net pay = base pay + bonus - deductions - advance recovery (cannot go below zero).
//
// Days are counted in half-day "units" (2 units = 1 day) so no floating point is used.

type CalcIn struct {
	SalaryType  string // monthly | daily
	BaseSalary  int64  // paise per month or per day
	DaysInMonth int
	Present     int
	HalfDays    int
	Leave       int
}

type CalcOut struct {
	PayableUnits int   // half-days
	BasePay      int64 // paise
}

// PayableUnits converts attendance counts to half-day units under the rules above.
func PayableUnits(salaryType string, present, half, leave, daysInMonth int) int {
	u := present*2 + half
	if salaryType == "monthly" {
		u += leave * 2
		if max := daysInMonth * 2; u > max {
			u = max
		}
	}
	return u
}

// Calc returns the payable days and base pay for one employee-month.
func Calc(in CalcIn) CalcOut {
	u := PayableUnits(in.SalaryType, in.Present, in.HalfDays, in.Leave, in.DaysInMonth)
	var pay int64
	if in.DaysInMonth > 0 {
		if in.SalaryType == "monthly" {
			den := int64(2 * in.DaysInMonth)
			pay = (in.BaseSalary*int64(u) + den/2) / den // round half up
		} else {
			pay = (in.BaseSalary*int64(u) + 1) / 2
		}
	}
	return CalcOut{PayableUnits: u, BasePay: pay}
}

// NetPay is base + bonus - deductions - advance recovery.
func NetPay(basePay, bonus, deductions, recovery int64) int64 {
	return basePay + bonus - deductions - recovery
}
