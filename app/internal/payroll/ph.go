package payroll

import "math"

// PHRules holds versioned statutory parameters. Amounts are centavos.
type PHRules struct {
	Version string

	// SSS: simplified bracket table (MSC min/max/step and rate). For SME MVP we
	// model the common schedule shape: employee 5% of MSC, employer 10% of MSC
	// (excludes EC, which varies by bracket; EC can be added as table field).
	SSS employeeEmployerRate
	// PhilHealth: premium rate of monthly basic, split 50/50, with floor/ceiling.
	PhilHealth philHealthRule
	// Pag-IBIG: employee/employer rates with max monthly compensation base.
	PagIBIG pagibigRule

	Tax TaxTable
}

type employeeEmployerRate struct {
	EmployeeRate float64
	EmployerRate float64
	MinMSC       int64 // centavos
	MaxMSC       int64 // centavos
	Step         int64 // centavos
}

type philHealthRule struct {
	Rate          float64 // total premium rate
	MinBase       int64
	MaxBase       int64
	EmployeeShare float64 // 0.5
	EmployerShare float64 // 0.5
}

type pagibigRule struct {
	EmployeeRateLow  float64 // for base <= threshold
	EmployeeRateHigh float64
	EmployerRate     float64
	Threshold        int64
	MaxBase          int64
}

type TaxBracket struct {
	UpTo       int64   // annual taxable income upper bound, centavos; math.MaxInt64 for top
	BaseTax    int64   // annual base tax, centavos
	Rate       float64 // marginal rate on excess over ExcessOver
	ExcessOver int64   // annual excess-over amount, centavos
}

// TaxTable is an annual BIR withholding-style table (TRAIN) applied to
// annualized taxable compensation, then divided back to period.
type TaxTable struct {
	Annual []TaxBracket
}

func DefaultPHRules() PHRules {
	return PHRules{
		Version: "PH-2024-TRAIN-SSS2023-PH5-HDMF200",
		SSS: employeeEmployerRate{
			EmployeeRate: 0.05,
			EmployerRate: 0.10,
			MinMSC:       400000,  // PHP 4,000
			MaxMSC:       3000000, // PHP 30,000
			Step:         50000,   // PHP 500
		},
		PhilHealth: philHealthRule{
			Rate:          0.05,
			MinBase:       1000000,  // PHP 10,000
			MaxBase:       10000000, // PHP 100,000
			EmployeeShare: 0.5,
			EmployerShare: 0.5,
		},
		PagIBIG: pagibigRule{
			EmployeeRateLow:  0.01,
			EmployeeRateHigh: 0.02,
			EmployerRate:     0.02,
			Threshold:        150000, // PHP 1,500
			MaxBase:          500000, // PHP 5,000 (contribution base cap)
		},
		Tax: DefaultAnnualTaxTable(),
	}
}

// DefaultAnnualTaxTable returns the TRAIN annual withholding table (BIR) in centavos.
// Source basis: TRAIN law brackets (common payroll implementation). This is versioned data.
func DefaultAnnualTaxTable() TaxTable {
	return TaxTable{Annual: []TaxBracket{
		{UpTo: 25000000, BaseTax: 0, Rate: 0.00, ExcessOver: 0},                      // <= 250,000
		{UpTo: 40000000, BaseTax: 0, Rate: 0.15, ExcessOver: 25000000},               // 250k-400k
		{UpTo: 80000000, BaseTax: 2250000, Rate: 0.20, ExcessOver: 40000000},         // 400k-800k (base 22,500)
		{UpTo: 200000000, BaseTax: 10250000, Rate: 0.25, ExcessOver: 80000000},       // 800k-2M (base 102,500)
		{UpTo: 800000000, BaseTax: 40250000, Rate: 0.30, ExcessOver: 200000000},      // 2M-8M (base 402,500)
		{UpTo: math.MaxInt64, BaseTax: 220250000, Rate: 0.35, ExcessOver: 800000000}, // >8M (base 2,202,500)
	}}
}

// Input is the payroll computation input for one employee for one period.
type Input struct {
	BaseMonthly         int64   // centavos
	PayFrequency        string  // monthly, semi-monthly
	WorkDays            float64 // scheduled work days in period (default by frequency)
	DaysWorked          float64 // actual days worked/paid in period
	TaxableAllowance    int64   // centavos for the period (taxable)
	NontaxableAllowance int64   // centavos for the period (non-taxable)
	OtherEarnings       int64   // centavos (OT/adjustments etc., taxable)
	OtherDeductions     int64   // centavos (loans etc., non-statutory)
}

// Result is the computed payslip amounts.
type Result struct {
	BasicPay            int64
	TaxableAllowance    int64
	NontaxableAllowance int64
	Gross               int64
	SSSEmployee         int64
	SSSEmployer         int64
	PhilHealthEE        int64
	PhilHealthER        int64
	PagIBIGEE           int64
	PagIBIGER           int64
	WithholdingTax      int64
	OtherDeductions     int64
	Net                 int64
	RuleVersion         string
}

func periodsPerYear(freq string) int {
	switch freq {
	case "semi-monthly":
		return 24
	default:
		return 12
	}
}

func defaultWorkDays(freq string) float64 {
	if freq == "semi-monthly" {
		return 11
	} // default scheduled work days per semi-monthly period (8h/day)
	return 22 // default scheduled work days per monthly period (8h/day)
}

// Compute computes PH statutory deductions and net pay.
// Policy (explicit): basic is prorated by attendance (daysWorked/workDays) when provided;
// taxable allowances/earnings are added to taxable gross; non-taxable allowances are added after tax.
// SSS/PhilHealth/Pag-IBIG are based on monthly base (not prorated by attendance in this MVP) and split per period;
// withholding tax uses annualized taxable compensation (gross taxable - employee statutory contributions).
func Compute(in Input, r PHRules) Result {
	periods := periodsPerYear(in.PayFrequency)
	workDays := in.WorkDays
	daysWorked := in.DaysWorked
	if workDays <= 0 {
		workDays = defaultWorkDays(in.PayFrequency)
		if daysWorked <= 0 {
			daysWorked = workDays
		}
	} else {
		if daysWorked < 0 {
			daysWorked = 0
		}
		// When DaysWorked is unspecified (0) but WorkDays is specified, treat as explicit zero
		// only impossible to distinguish; callers in this codebase always pass both.
		if daysWorked > workDays {
			daysWorked = workDays
		}
	}

	periodBase := in.BaseMonthly
	if periods == 24 {
		periodBase = divRound(in.BaseMonthly, 2)
	}
	attendanceFactor := daysWorked / workDays
	basic := roundCentavos(float64(periodBase) * attendanceFactor)

	grossTaxable := basic + in.TaxableAllowance + in.OtherEarnings
	gross := grossTaxable + in.NontaxableAllowance

	// statutory on monthly base (policy), then split by period
	sssEE, sssER := computeSSS(in.BaseMonthly, r.SSS)
	phEE, phER := computePhilHealth(in.BaseMonthly, r.PhilHealth)
	piEE, piER := computePagIBIG(in.BaseMonthly, r.PagIBIG)

	perPeriod := func(monthly int64) int64 {
		if periods == 24 {
			return divRound(monthly, 2)
		}
		return monthly
	}
	sssEEp, sssERp := perPeriod(sssEE), perPeriod(sssER)
	phEEp, phERp := perPeriod(phEE), perPeriod(phER)
	piEEp, piERp := perPeriod(piEE), perPeriod(piER)

	taxablePeriod := grossTaxable - sssEEp - phEEp - piEEp
	if taxablePeriod < 0 {
		taxablePeriod = 0
	}
	annualTaxable := taxablePeriod * int64(periods)
	annualTax := computeAnnualTax(annualTaxable, r.Tax)
	tax := divRound(annualTax, int64(periods))

	deductions := sssEEp + phEEp + piEEp + tax + in.OtherDeductions
	net := gross - deductions
	if net < 0 {
		net = 0
	}
	return Result{
		BasicPay:            basic,
		TaxableAllowance:    in.TaxableAllowance,
		NontaxableAllowance: in.NontaxableAllowance,
		Gross:               gross,
		SSSEmployee:         sssEEp,
		SSSEmployer:         sssERp,
		PhilHealthEE:        phEEp,
		PhilHealthER:        phERp,
		PagIBIGEE:           piEEp,
		PagIBIGER:           piERp,
		WithholdingTax:      tax,
		OtherDeductions:     in.OtherDeductions,
		Net:                 net,
		RuleVersion:         r.Version,
	}
}

func computeSSS(monthlyBase int64, r employeeEmployerRate) (ee, er int64) {
	msc := monthlyBase
	if msc < r.MinMSC {
		msc = r.MinMSC
	}
	if msc > r.MaxMSC {
		msc = r.MaxMSC
	}
	// round MSC up to step
	if r.Step > 0 {
		rem := msc % r.Step
		if rem != 0 {
			msc = msc + (r.Step - rem)
		}
	}
	if msc > r.MaxMSC {
		msc = r.MaxMSC
	}
	ee = roundCentavos(float64(msc) * r.EmployeeRate)
	er = roundCentavos(float64(msc) * r.EmployerRate)
	return
}

func computePhilHealth(monthlyBase int64, r philHealthRule) (ee, er int64) {
	base := monthlyBase
	if base < r.MinBase {
		base = r.MinBase
	}
	if base > r.MaxBase {
		base = r.MaxBase
	}
	premium := roundCentavos(float64(base) * r.Rate)
	ee = roundCentavos(float64(premium) * r.EmployeeShare)
	er = premium - ee
	return
}

func computePagIBIG(monthlyBase int64, r pagibigRule) (ee, er int64) {
	base := monthlyBase
	if base > r.MaxBase {
		base = r.MaxBase
	}
	if base < 0 {
		base = 0
	}
	eeRate := r.EmployeeRateHigh
	if monthlyBase <= r.Threshold {
		eeRate = r.EmployeeRateLow
	}
	ee = roundCentavos(float64(base) * eeRate)
	er = roundCentavos(float64(base) * r.EmployerRate)
	// common cap: employee max 100 pesos at 5k base with 2%
	if ee > 10000 {
		// not capped by default; cap is represented via MaxBase/rate but keep sane
	}
	return
}

func computeAnnualTax(annualTaxable int64, t TaxTable) int64 {
	if annualTaxable <= 0 {
		return 0
	}
	for _, b := range t.Annual {
		if annualTaxable <= b.UpTo {
			excess := annualTaxable - b.ExcessOver
			if excess < 0 {
				excess = 0
			}
			return b.BaseTax + roundCentavos(float64(excess)*b.Rate)
		}
	}
	return 0
}

func roundCentavos(v float64) int64 {
	return int64(math.Round(v))
}

func divRound(v, d int64) int64 {
	if d == 0 {
		return 0
	}
	return int64(math.Round(float64(v) / float64(d)))
}
