package store

import (
	"fmt"
	"math"
	"strings"
	"time"

	"erp/internal/domain"
	"erp/internal/payroll"
)

// Attendance row sources.
const (
	AttendanceSourceCalendar = "calendar"
	AttendanceSourceManual   = "manual"
	AttendanceSourceLegacy   = "legacy"
)

func normalizeOrgID(orgID int64) int64 {
	if orgID <= 0 {
		return 1
	}
	return orgID
}

// dateOnlyUTC normalizes a timestamp to a date-only UTC midnight value.
func dateOnlyUTC(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func defaultWorkDaysFor(freq domain.PayFrequency) float64 {
	if freq == domain.PayMonthly {
		return 22
	}
	return 11
}

// defaultsOrFrequency returns the calendar defaults when they yield a positive
// scheduled day count, or the pay-frequency defaults (11 semi-monthly / 22
// monthly) when the calendar yields none. Shared by both stores' ListAttendance
// synthesis and CreatePayrollRun fallback so payslips never store 0/0.
func defaultsOrFrequency(defs payroll.AttendanceDefaults, freq domain.PayFrequency) payroll.AttendanceDefaults {
	if defs.ScheduledDays > 0 && defs.WorkDays > 0 {
		return defs
	}
	n := defaultWorkDaysFor(freq)
	return payroll.AttendanceDefaults{
		ScheduledDays:     n,
		PaidNotWorkedDays: 0,
		WorkedDays:        n,
		WorkDays:          n,
		DaysWorked:        n,
	}
}

// calendarDefaults computes the calendar-derived attendance defaults for a
// period using the employee's active schedule (or the policy fallback) and the
// org's active holidays. All Phase 1 call sites use DefaultCalendarPolicy().
func calendarDefaults(period domain.PayPeriod, sched *domain.WorkSchedule, holidays []domain.Holiday) (payroll.AttendanceDefaults, error) {
	policy := payroll.DefaultCalendarPolicy()
	workDays := policy.FallbackWorkDays
	if sched != nil && sched.Active {
		if parsed, err := payroll.ParseWorkDays(sched.WorkDays); err == nil && len(parsed) > 0 {
			workDays = parsed
		}
	}
	calHolidays := make([]payroll.CalendarHoliday, 0, len(holidays))
	for _, h := range holidays {
		if !h.Active {
			continue
		}
		calHolidays = append(calHolidays, payroll.CalendarHoliday{
			ID: h.ID, Date: dateOnlyUTC(h.Date), Name: h.Name,
			Kind: h.Kind, Scope: h.Scope, Active: h.Active,
		})
	}
	cal, err := payroll.BuildCalendar(period.StartDate, period.EndDate, workDays, calHolidays, policy)
	if err != nil {
		return payroll.AttendanceDefaults{}, err
	}
	return cal.Defaults(), nil
}

func applySnapshotDefaults(a *domain.AttendanceRecord, defs payroll.AttendanceDefaults) {
	a.ScheduledDays = defs.ScheduledDays
	a.PaidNotWorkedDays = defs.PaidNotWorkedDays
	a.WorkedDays = defs.WorkedDays
	a.WorkDays = defs.WorkDays
	a.DaysWorked = defs.DaysWorked
}

func synthesizeAttendance(period domain.PayPeriod, e domain.EmployeePH, defs payroll.AttendanceDefaults) domain.AttendanceRecord {
	a := domain.AttendanceRecord{
		ID:           0,
		OrgID:        normalizeOrgID(e.OrgID),
		PeriodID:     period.ID,
		PeriodCode:   period.Code,
		EmployeeID:   e.ID,
		EmployeeCode: e.Code,
		EmployeeName: e.Name,
		Department:   e.Department,
		Pinned:       false,
		Source:       AttendanceSourceCalendar,
	}
	applySnapshotDefaults(&a, defaultsOrFrequency(defs, e.PayFrequency))
	return a
}

// validateHoliday enforces the Go-side validation rules from contract Section2.
func validateHoliday(h domain.Holiday) (domain.Holiday, error) {
	h.Name = strings.TrimSpace(h.Name)
	if h.Name == "" {
		return domain.Holiday{}, fmt.Errorf("holiday name is required")
	}
	if h.Date.IsZero() {
		return domain.Holiday{}, fmt.Errorf("holiday date is required")
	}
	h.Date = dateOnlyUTC(h.Date)
	if h.Kind == "" {
		h.Kind = domain.HolidayKindRegular
	}
	switch h.Kind {
	case domain.HolidayKindRegular, domain.HolidayKindSpecialNonWorking, domain.HolidayKindSpecialWorking:
	default:
		return domain.Holiday{}, fmt.Errorf("invalid holiday kind %q", h.Kind)
	}
	if h.Scope == "" {
		h.Scope = domain.HolidayScopeNational
	}
	h.Scope = strings.TrimSpace(h.Scope)
	switch h.Scope {
	case domain.HolidayScopeNational, domain.HolidayScopeRegional, domain.HolidayScopeCompany:
	default:
		return domain.Holiday{}, fmt.Errorf("invalid holiday scope %q", h.Scope)
	}
	if h.ID == 0 && !h.Active {
		h.Active = true
	}
	h.OrgID = normalizeOrgID(h.OrgID)
	return h, nil
}

// validateWorkSchedule enforces the Go-side validation rules from contract Section2.
func validateWorkSchedule(s domain.WorkSchedule) (domain.WorkSchedule, error) {
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" {
		return domain.WorkSchedule{}, fmt.Errorf("work schedule name is required")
	}
	days, err := payroll.ParseWorkDays(s.WorkDays)
	if err != nil {
		return domain.WorkSchedule{}, err
	}
	s.WorkDays = payroll.FormatWorkDays(days)
	if s.HoursPerDay == 0 {
		s.HoursPerDay = 8
	}
	if math.IsNaN(s.HoursPerDay) || math.IsInf(s.HoursPerDay, 0) || s.HoursPerDay <= 0 || s.HoursPerDay > 24 {
		return domain.WorkSchedule{}, fmt.Errorf("invalid hours per day: %v", s.HoursPerDay)
	}
	if s.ID == 0 && !s.Active {
		s.Active = true
	}
	s.OrgID = normalizeOrgID(s.OrgID)
	return s, nil
}

// normalizeAttendance applies the UpsertAttendance validation/normalization and
// pin rules from contract Section4. It is shared by Memory and Postgres.
func normalizeAttendance(a domain.AttendanceRecord, defs payroll.AttendanceDefaults, freq domain.PayFrequency) (domain.AttendanceRecord, error) {
	for _, v := range []float64{a.WorkDays, a.DaysWorked, a.ScheduledDays, a.PaidNotWorkedDays, a.WorkedDays} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return domain.AttendanceRecord{}, fmt.Errorf("attendance days must be finite numbers")
		}
	}
	orgID := normalizeOrgID(a.OrgID)
	note := a.Note

	hasBreakdown := a.ScheduledDays != 0 || a.PaidNotWorkedDays != 0 || a.WorkedDays != 0
	hasLegacy := a.WorkDays != 0 || a.DaysWorked != 0
	submitted := hasBreakdown || hasLegacy

	// Unpinned programmatic path: recompute all three counts from the current
	// calendar, preserving only the note. Only when NO day values are submitted
	// (or an explicit calendar source with zero values). Any submitted counts
	// are a manual intent and must never be silently discarded.
	if !a.Pinned && !submitted && (a.Source == "" || a.Source == AttendanceSourceCalendar) {
		a = domain.AttendanceRecord{
			OrgID: orgID, PeriodID: a.PeriodID, EmployeeID: a.EmployeeID, Note: note,
		}
		applySnapshotDefaults(&a, defs)
		a.Pinned = false
		a.Source = AttendanceSourceCalendar
		return a, nil
	}

	if hasBreakdown {
		if a.ScheduledDays <= 0 || a.ScheduledDays > 366 ||
			a.PaidNotWorkedDays < 0 || a.PaidNotWorkedDays > a.ScheduledDays ||
			a.WorkedDays < 0 || a.WorkedDays+a.PaidNotWorkedDays > a.ScheduledDays {
			return domain.AttendanceRecord{}, fmt.Errorf("invalid attendance days: scheduled must be 1..366, paid not worked 0..scheduled, worked 0..(scheduled - paid)")
		}
		a.WorkDays = a.ScheduledDays
		a.DaysWorked = a.WorkedDays + a.PaidNotWorkedDays
	} else {
		// Legacy path: all three breakdown fields are zero.
		a.ScheduledDays = a.WorkDays
		if a.ScheduledDays == 0 {
			a.ScheduledDays = defaultWorkDaysFor(freq)
		}
		a.PaidNotWorkedDays = 0
		a.WorkedDays = a.DaysWorked
		if a.ScheduledDays <= 0 || a.ScheduledDays > 366 ||
			a.WorkedDays < 0 || a.WorkedDays > a.ScheduledDays {
			return domain.AttendanceRecord{}, fmt.Errorf("invalid attendance days: worked must be between 0 and scheduled days (max 366)")
		}
		a.WorkDays = a.ScheduledDays
		a.DaysWorked = a.WorkedDays
	}
	a.ID = 0
	a.PeriodCode = ""
	a.EmployeeCode = ""
	a.EmployeeName = ""
	a.Department = ""
	a.OrgID = orgID
	a.Pinned = true
	a.Source = AttendanceSourceManual
	return a, nil
}
