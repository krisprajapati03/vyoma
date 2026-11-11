package hr

import "testing"

func TestCalcMonthly(t *testing.T) {
	// 30,000 rupees, 30-day month, 24 present + 2 half days + 1 leave (paid) = 26 + ... 24+1+1 = 26 days
	got := Calc(CalcIn{SalaryType: "monthly", BaseSalary: 3000000, DaysInMonth: 30, Present: 24, HalfDays: 2, Leave: 1})
	if got.PayableUnits != 52 {
		t.Fatalf("units = %d, want 52", got.PayableUnits)
	}
	if got.BasePay != 2600000 { // 30000 * 26 / 30 = 26000 rupees
		t.Fatalf("base pay = %d, want 2600000", got.BasePay)
	}
}

func TestCalcMonthlyCappedAtSalary(t *testing.T) {
	got := Calc(CalcIn{SalaryType: "monthly", BaseSalary: 1000000, DaysInMonth: 28, Present: 28, Leave: 5})
	if got.BasePay != 1000000 {
		t.Fatalf("base pay = %d, want 1000000", got.BasePay)
	}
}

func TestCalcMonthlyRounding(t *testing.T) {
	// 10000 rupees / 31 days x 1 day = 322.58 rupees -> 32258 paise
	got := Calc(CalcIn{SalaryType: "monthly", BaseSalary: 1000000, DaysInMonth: 31, Present: 1})
	if got.BasePay != 32258 {
		t.Fatalf("base pay = %d, want 32258", got.BasePay)
	}
}

func TestCalcDaily(t *testing.T) {
	// 500 rupees a day, 20 present, 3 half days, 2 leave (unpaid) = 21.5 days = 10750 rupees
	got := Calc(CalcIn{SalaryType: "daily", BaseSalary: 50000, DaysInMonth: 30, Present: 20, HalfDays: 3, Leave: 2})
	if got.PayableUnits != 43 {
		t.Fatalf("units = %d, want 43", got.PayableUnits)
	}
	if got.BasePay != 1075000 {
		t.Fatalf("base pay = %d, want 1075000", got.BasePay)
	}
}

func TestCalcNoAttendance(t *testing.T) {
	if got := Calc(CalcIn{SalaryType: "monthly", BaseSalary: 2000000, DaysInMonth: 30}); got.BasePay != 0 {
		t.Fatalf("base pay = %d, want 0", got.BasePay)
	}
}

func TestNetPay(t *testing.T) {
	if got := NetPay(2600000, 100000, 50000, 500000); got != 2150000 {
		t.Fatalf("net = %d, want 2150000", got)
	}
}
