package store

import (
	"context"
	"errors"

	"erp/internal/domain"
)

// Sentinel errors returned by calendar/payroll operations so handlers can map
// failures to the right HTTP status without leaking database internals.
var (
	ErrPayPeriodNotFound    = errors.New("pay period not found")
	ErrPayPeriodHasRuns     = errors.New("pay period has payroll runs")
	ErrEmployeeNotFound     = errors.New("employee not found")
	ErrHolidayNotFound      = errors.New("holiday not found")
	ErrWorkScheduleNotFound = errors.New("work schedule not found")
	ErrWorkScheduleInUse    = errors.New("work schedule is assigned to employees")
)

type PayrollStore interface {
	ListEmployeesPH(ctx context.Context) ([]domain.EmployeePH, error)
	UpsertEmployeePH(ctx context.Context, e domain.EmployeePH) (domain.EmployeePH, error)
	ListPayPeriods(ctx context.Context) ([]domain.PayPeriod, error)
	CreatePayPeriod(ctx context.Context, p domain.PayPeriod) (domain.PayPeriod, error)
	DeletePayPeriod(ctx context.Context, id int64) error
	ListPayrollRuns(ctx context.Context) ([]domain.PayrollRun, error)
	GetPayrollRun(ctx context.Context, id int64) (domain.PayrollRun, error)
	CreatePayrollRun(ctx context.Context, periodID int64) (domain.PayrollRun, error)
	FinalizePayrollRun(ctx context.Context, id int64) (domain.PayrollRun, error)
	DeletePayrollRun(ctx context.Context, id int64) error

	ListAttendance(ctx context.Context, periodID int64) ([]domain.AttendanceRecord, error)
	UpsertAttendance(ctx context.Context, a domain.AttendanceRecord) (domain.AttendanceRecord, error)
	UnpinAttendance(ctx context.Context, periodID, employeeID int64) (domain.AttendanceRecord, error)

	ListHolidays(ctx context.Context, orgID int64) ([]domain.Holiday, error)
	UpsertHoliday(ctx context.Context, h domain.Holiday) (domain.Holiday, error)
	DeleteHoliday(ctx context.Context, id int64) error

	ListWorkSchedules(ctx context.Context, orgID int64) ([]domain.WorkSchedule, error)
	UpsertWorkSchedule(ctx context.Context, s domain.WorkSchedule) (domain.WorkSchedule, error)
	DeleteWorkSchedule(ctx context.Context, id int64) error
	SetEmployeeWorkSchedule(ctx context.Context, employeeID, scheduleID int64) (domain.EmployeePH, error)
}
