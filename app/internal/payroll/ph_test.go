package payroll

import "testing"

func TestComputeSSSBracketAndCaps(t *testing.T) {
	r := DefaultPHRules()
	ee, er := computeSSS(2000000, r.SSS) // 20,000 monthly
	if ee != 100000 {                    // 5% of 20,000 = 1,000
		t.Fatalf("sss ee = %d want 100000", ee)
	}
	if er != 200000 {
		t.Fatalf("sss er = %d want 200000", er)
	}

	ee2, _ := computeSSS(100000, r.SSS) // below min MSC  to  min 4,000
	if ee2 != 20000 {
		t.Fatalf("sss ee min = %d want 20000", ee2)
	}
	ee3, _ := computeSSS(99999999, r.SSS) // above max
	if ee3 != 150000 {                    // 5% of 30,000
		t.Fatalf("sss ee max = %d want 150000", ee3)
	}
}

func TestComputePhilHealth(t *testing.T) {
	r := DefaultPHRules()
	ee, er := computePhilHealth(2000000, r.PhilHealth) // 20,000
	// 5% of 20,000 = 1,000; split 500/500
	if ee != 50000 || er != 50000 {
		t.Fatalf("ph = %d/%d want 50000/50000", ee, er)
	}
	eeMin, erMin := computePhilHealth(500000, r.PhilHealth) // floor 10,000 => 500 premium
	if eeMin != 25000 || erMin != 25000 {
		t.Fatalf("ph min = %d/%d want 25000/25000", eeMin, erMin)
	}
}

func TestComputePagIBIG(t *testing.T) {
	r := DefaultPHRules()
	ee, er := computePagIBIG(500000, r.PagIBIG) // 5,000 base cap
	if ee != 10000 || er != 10000 {             // 2%/2% of 5,000
		t.Fatalf("pagibig = %d/%d want 10000/10000", ee, er)
	}
	eeLow, _ := computePagIBIG(100000, r.PagIBIG) // <=1500 => 1%
	if eeLow != 1000 {
		t.Fatalf("pagibig low ee = %d want 1000", eeLow)
	}
}

func TestComputeAnnualTax(t *testing.T) {
	r := DefaultPHRules()
	if got := computeAnnualTax(25000000, r.Tax); got != 0 {
		t.Fatalf("tax 250k = %d", got)
	}
	// 500,000 annual taxable: 22,500 + 20% of (100,000) = 42,500
	if got := computeAnnualTax(50000000, r.Tax); got != 4250000 {
		t.Fatalf("tax 500k = %d want 4250000", got)
	}
}

func TestComputeSemiMonthly(t *testing.T) {
	r := DefaultPHRules()
	res := Compute(Input{BaseMonthly: 3000000, PayFrequency: "semi-monthly"}, r) // 30,000/mo
	if res.BasicPay != 1500000 || res.Gross != 1500000 {
		t.Fatalf("basic/gross = %d/%d want 1500000/1500000", res.BasicPay, res.Gross)
	}
	// SSS 30k MSC: 1500/3000 monthly => 750/1500 per period
	if res.SSSEmployee != 75000 || res.SSSEmployer != 150000 {
		t.Fatalf("sss = %d/%d", res.SSSEmployee, res.SSSEmployer)
	}
	// PhilHealth 30k: 1500 monthly => 750 per period split 375/375
	if res.PhilHealthEE != 37500 || res.PhilHealthER != 37500 {
		t.Fatalf("ph = %d/%d", res.PhilHealthEE, res.PhilHealthER)
	}
	// PagIBIG 5k cap: 100/100 monthly => 50/50 per period
	if res.PagIBIGEE != 5000 || res.PagIBIGER != 5000 {
		t.Fatalf("pi = %d/%d", res.PagIBIGEE, res.PagIBIGER)
	}
	// taxable period = 1,500,000 - 75,000 - 37,500 - 5,000 = 1,382,500; annual 33,180,000
	// tax annual: 0 + 15%*(33,180,000-25,000,000)=15%*8,180,000=1,227,000; per period 51,125
	if res.WithholdingTax != 51125 {
		t.Fatalf("tax = %d want 51125", res.WithholdingTax)
	}
	wantNet := res.Gross - res.SSSEmployee - res.PhilHealthEE - res.PagIBIGEE - res.WithholdingTax - res.OtherDeductions
	if res.Net != wantNet {
		t.Fatalf("net = %d want %d", res.Net, wantNet)
	}
	if res.RuleVersion == "" {
		t.Fatal("missing rule version")
	}
}

func TestComputeAttendanceProrationAndAllowances(t *testing.T) {
	r := DefaultPHRules()
	full := Compute(Input{BaseMonthly: 3000000, PayFrequency: "semi-monthly", WorkDays: 10, DaysWorked: 10, TaxableAllowance: 100000, NontaxableAllowance: 50000}, r)
	half := Compute(Input{BaseMonthly: 3000000, PayFrequency: "semi-monthly", WorkDays: 10, DaysWorked: 5, TaxableAllowance: 100000, NontaxableAllowance: 50000}, r)
	if full.BasicPay != 1500000 {
		t.Fatalf("full basic=%d", full.BasicPay)
	}
	if half.BasicPay != 750000 {
		t.Fatalf("half basic=%d", half.BasicPay)
	}
	if half.Gross >= full.Gross {
		t.Fatalf("expected lower gross when absent: %d vs %d", half.Gross, full.Gross)
	}
	if half.Net >= full.Net {
		t.Fatalf("expected lower net when absent: %d vs %d", half.Net, full.Net)
	}
	// non-taxable allowance still included in gross/net but not taxable base; net should reflect it
	noAllow := Compute(Input{BaseMonthly: 3000000, PayFrequency: "semi-monthly", WorkDays: 10, DaysWorked: 10}, r)
	if full.Net <= noAllow.Net {
		t.Fatalf("non-taxable allowance should increase net: %d vs %d", full.Net, noAllow.Net)
	}
}

func TestComputeMonthlyNoTaxLowIncome(t *testing.T) {
	r := DefaultPHRules()
	res := Compute(Input{BaseMonthly: 1500000, PayFrequency: "monthly"}, r) // 15,000
	if res.WithholdingTax != 0 {
		t.Fatalf("expected no withholding tax for 15k monthly, got %d", res.WithholdingTax)
	}
	if res.Net <= 0 || res.Net >= res.Gross {
		t.Fatalf("net unexpected: %d gross %d", res.Net, res.Gross)
	}
}

func TestComputeDeterministic(t *testing.T) {
	r := DefaultPHRules()
	in := Input{BaseMonthly: 4500000, PayFrequency: "semi-monthly", OtherEarnings: 200000, OtherDeductions: 50000}
	a := Compute(in, r)
	b := Compute(in, r)
	if a != b {
		t.Fatalf("non-deterministic: %+v vs %+v", a, b)
	}
}
