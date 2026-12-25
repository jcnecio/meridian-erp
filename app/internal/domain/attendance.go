package domain

type AttendanceRecord struct {
	ID           int64
	PeriodID     int64
	PeriodCode   string
	EmployeeID   int64
	EmployeeCode string
	EmployeeName string
	Department   string
	WorkDays     float64 // payroll denominator = ScheduledDays
	DaysWorked   float64 // payroll numerator = WorkedDays + PaidNotWorkedDays
	Note         string

	OrgID             int64
	ScheduledDays     float64
	PaidNotWorkedDays float64
	WorkedDays        float64
	Pinned            bool
	Source            string // manual | calendar | legacy
}
