package domain

import "time"

type PayFrequency string

const (
	PayMonthly     PayFrequency = "monthly"
	PaySemiMonthly PayFrequency = "semi-monthly"
)

type PayrollStatus string

const (
	PayrollDraft     PayrollStatus = "draft"
	PayrollFinalized PayrollStatus = "finalized"
)

// EmployeePH extends the basic employee record with PH payroll fields.
// Amounts are minor units (centavos).
type EmployeePH struct {
	ID                         int64
	Code                       string
	Name                       string
	Department                 string
	Role                       string
	Status                     string // active/inactive
	HireDate                   time.Time
	BaseMonthly                int64 // centavos
	PayFrequency               PayFrequency
	SSSNumber                  string
	PhilHealthNo               string
	PagIBIGNo                  string
	TIN                        string
	TaxableAllowanceMonthly    int64 // centavos
	NontaxableAllowanceMonthly int64 // centavos
	OrgID                      int64 // defaults to 1 when zero
	WorkScheduleID             int64 // 0 = use the default work schedule
}

type PayPeriod struct {
	ID        int64
	Code      string
	StartDate time.Time
	EndDate   time.Time
	PayDate   time.Time
	Frequency PayFrequency
}

type PayrollRun struct {
	ID          int64
	PeriodID    int64
	PeriodCode  string
	Status      PayrollStatus
	RuleVersion string
	CreatedAt   time.Time
	Notes       string
	Lines       []Payslip
	Totals      PayrollTotals
}

type PayrollTotals struct {
	Gross       int64
	SSS         int64
	PhilHealth  int64
	PagIBIG     int64
	Tax         int64
	Deductions  int64
	Net         int64
	EmployerSSS int64
	EmployerPH  int64
	EmployerPI  int64
}

type Payslip struct {
	ID                  int64
	RunID               int64
	EmployeeID          int64
	EmployeeCode        string
	EmployeeName        string
	Department          string
	BaseMonthly         int64
	DaysWorked          float64
	WorkDays            float64
	BasicPay            int64
	TaxableAllowance    int64
	NontaxableAllowance int64
	GrossPay            int64
	SSSEmployee         int64
	SSSEmployer         int64
	PhilHealthEE        int64
	PhilHealthER        int64
	PagIBIGEE           int64
	PagIBIGER           int64
	WithholdingTax      int64
	OtherDeductions     int64
	NetPay              int64
	RuleVersion         string
}
