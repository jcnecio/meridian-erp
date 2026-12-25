package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"erp/internal/domain"
	"erp/internal/payroll"
)

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func (m *Memory) seedPayroll() {
	now := time.Now().UTC()
	schedule := domain.WorkSchedule{
		ID: 1, OrgID: 1, Name: "Standard (Mon-Fri)", WorkDays: "1,2,3,4,5",
		HoursPerDay: 8, IsDefault: true, Active: true, CreatedAt: now, UpdatedAt: now,
	}
	m.workSchedules = []domain.WorkSchedule{schedule}
	m.employeesPH = []domain.EmployeePH{
		{ID: 1, OrgID: 1, Code: "E-1001", Name: "Maya Chen", Department: "Finance", Role: "Controller", Status: "active", HireDate: now.AddDate(-2, 0, 0), BaseMonthly: 8000000, PayFrequency: domain.PaySemiMonthly, SSSNumber: "34-1234567-8", PhilHealthNo: "12-345678901-2", PagIBIGNo: "1234-5678-9012", TIN: "123-456-789", TaxableAllowanceMonthly: 500000, NontaxableAllowanceMonthly: 200000, WorkScheduleID: 1},
		{ID: 2, OrgID: 1, Code: "E-1002", Name: "Jonas Weber", Department: "Operations", Role: "Warehouse Lead", Status: "active", HireDate: now.AddDate(-1, -2, 0), BaseMonthly: 3000000, PayFrequency: domain.PaySemiMonthly, SSSNumber: "34-7654321-0", PhilHealthNo: "98-765432109-8", PagIBIGNo: "9876-5432-1098", TIN: "987-654-321", TaxableAllowanceMonthly: 200000, NontaxableAllowanceMonthly: 150000, WorkScheduleID: 1},
		{ID: 3, OrgID: 1, Code: "E-1003", Name: "Priya Nair", Department: "Sales", Role: "Account Executive", Status: "active", HireDate: now.AddDate(0, -8, 0), BaseMonthly: 4500000, PayFrequency: domain.PaySemiMonthly, SSSNumber: "35-1111222-3", PhilHealthNo: "11-223344556-6", PagIBIGNo: "1111-2222-3333", TIN: "111-222-333", TaxableAllowanceMonthly: 300000, NontaxableAllowanceMonthly: 200000, WorkScheduleID: 1},
	}
	m.payPeriods = []domain.PayPeriod{
		{ID: 1, Code: "2026-12-A", StartDate: date(2026, 12, 1), EndDate: date(2026, 12, 15), PayDate: date(2026, 12, 15), Frequency: domain.PaySemiMonthly},
		{ID: 2, Code: "2026-12-B", StartDate: date(2026, 12, 16), EndDate: date(2026, 12, 31), PayDate: date(2026, 12, 31), Frequency: domain.PaySemiMonthly},
	}
	m.holidays = []domain.Holiday{
		{ID: 1, OrgID: 1, Date: date(2026, 12, 25), Name: "Christmas Day", Kind: domain.HolidayKindRegular, Scope: domain.HolidayScopeNational, Active: true, CreatedAt: now, UpdatedAt: now},
		{ID: 2, OrgID: 1, Date: date(2026, 12, 30), Name: "Rizal Day", Kind: domain.HolidayKindRegular, Scope: domain.HolidayScopeNational, Active: true, CreatedAt: now, UpdatedAt: now},
	}
	m.nextPayPeriodID = 3
	m.nextPayrollRunID = 1
	m.nextPayslipID = 1
	m.nextEmployeePHID = 4
	m.nextHolidayID = 3
	m.nextWorkScheduleID = 2
	// Mirror migration 0007's legacy backfill UPDATE on the in-memory seed.
	m.backfillLegacyAttendanceLocked()
}

func (m *Memory) backfillLegacyAttendanceLocked() {
	for i := range m.attendance {
		a := &m.attendance[i]
		if a.ScheduledDays == 0 && a.PaidNotWorkedDays == 0 && a.WorkedDays == 0 && a.WorkDays > 0 {
			a.ScheduledDays = a.WorkDays
			a.PaidNotWorkedDays = 0
			a.WorkedDays = a.DaysWorked
			a.Pinned = true
			a.Source = AttendanceSourceLegacy
		}
	}
}

// activeScheduleLocked resolves the employee's active schedule in their org.
// Zero, missing, or inactive => nil (policy fallback work days).
func (m *Memory) activeScheduleLocked(orgID, scheduleID int64) *domain.WorkSchedule {
	if scheduleID <= 0 {
		return nil
	}
	for i := range m.workSchedules {
		s := m.workSchedules[i]
		if s.ID == scheduleID && s.Active && normalizeOrgID(s.OrgID) == normalizeOrgID(orgID) {
			return &m.workSchedules[i]
		}
	}
	return nil
}

// resolveScheduleLocked resolves the effective active schedule for an employee:
// explicit assignment  to  org is_default active schedule  to  first active schedule
//
//	to  nil (policy fallback Mon-Fri). Caller must hold m.mu.
func (m *Memory) resolveScheduleLocked(orgID, scheduleID int64) *domain.WorkSchedule {
	orgID = normalizeOrgID(orgID)
	if s := m.activeScheduleLocked(orgID, scheduleID); s != nil {
		return s
	}
	var first *domain.WorkSchedule
	for i := range m.workSchedules {
		s := &m.workSchedules[i]
		if !s.Active || normalizeOrgID(s.OrgID) != orgID {
			continue
		}
		if s.IsDefault {
			return s
		}
		if first == nil || s.Name < first.Name || (s.Name == first.Name && s.ID < first.ID) {
			first = s
		}
	}
	return first
}

func (m *Memory) orgHolidaysLocked(orgID int64) []domain.Holiday {
	out := make([]domain.Holiday, 0, len(m.holidays))
	for _, h := range m.holidays {
		if h.Active && normalizeOrgID(h.OrgID) == normalizeOrgID(orgID) {
			out = append(out, h)
		}
	}
	return out
}

func (m *Memory) attendanceDefaultsLocked(period domain.PayPeriod, emp domain.EmployeePH) payroll.AttendanceDefaults {
	defs, err := calendarDefaults(period, m.resolveScheduleLocked(emp.OrgID, emp.WorkScheduleID), m.orgHolidaysLocked(emp.OrgID))
	if err != nil {
		return defaultsOrFrequency(payroll.AttendanceDefaults{}, emp.PayFrequency)
	}
	return defaultsOrFrequency(defs, emp.PayFrequency)
}

// refreshUnpinnedLocked recomputes all unpinned attendance rows for an org
// from the current calendar. Caller must hold m.mu.Lock.
func (m *Memory) refreshUnpinnedLocked(orgID int64) {
	orgID = normalizeOrgID(orgID)
	periods := map[int64]domain.PayPeriod{}
	for _, p := range m.payPeriods {
		periods[p.ID] = p
	}
	emps := map[int64]domain.EmployeePH{}
	for _, e := range m.employeesPH {
		emps[e.ID] = e
	}
	for i := range m.attendance {
		a := &m.attendance[i]
		if a.Pinned || normalizeOrgID(a.OrgID) != orgID {
			continue
		}
		p, okP := periods[a.PeriodID]
		e, okE := emps[a.EmployeeID]
		if !okP || !okE {
			continue
		}
		defs := m.attendanceDefaultsLocked(p, e)
		applySnapshotDefaults(a, defs)
		a.Source = AttendanceSourceCalendar
	}
}

func hydrateAttendanceLocked(a domain.AttendanceRecord, period domain.PayPeriod, e domain.EmployeePH) domain.AttendanceRecord {
	a.PeriodCode = period.Code
	a.EmployeeCode = e.Code
	a.EmployeeName = e.Name
	a.Department = e.Department
	a.OrgID = normalizeOrgID(e.OrgID)
	return a
}

func (m *Memory) ListEmployeesPH(ctx context.Context) ([]domain.EmployeePH, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := append([]domain.EmployeePH(nil), m.employeesPH...)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (m *Memory) UpsertEmployeePH(ctx context.Context, e domain.EmployeePH) (domain.EmployeePH, error) {
	e.Name = strings.TrimSpace(e.Name)
	if e.Name == "" {
		return domain.EmployeePH{}, fmt.Errorf("employee name is required")
	}
	if e.Code == "" {
		e.Code = fmt.Sprintf("E-%d", 1000+len(m.employeesPH)+1)
	}
	if e.PayFrequency == "" {
		e.PayFrequency = domain.PaySemiMonthly
	}
	if e.Status == "" {
		e.Status = "active"
	}
	e.OrgID = normalizeOrgID(e.OrgID)
	m.mu.Lock()
	defer m.mu.Unlock()
	if e.WorkScheduleID != 0 {
		s := m.activeScheduleLocked(e.OrgID, e.WorkScheduleID)
		if s == nil {
			return domain.EmployeePH{}, fmt.Errorf("work schedule %d not found: %w", e.WorkScheduleID, ErrWorkScheduleNotFound)
		}
	}
	for i := range m.employeesPH {
		if m.employeesPH[i].ID == e.ID && e.ID != 0 {
			e.HireDate = m.employeesPH[i].HireDate
			m.employeesPH[i] = e
			m.refreshUnpinnedLocked(e.OrgID)
			return e, nil
		}
	}
	if e.ID != 0 {
		return domain.EmployeePH{}, fmt.Errorf("employee %d not found: %w", e.ID, ErrEmployeeNotFound)
	}
	e.ID = m.nextEmployeePHID
	m.nextEmployeePHID++
	if e.HireDate.IsZero() {
		e.HireDate = time.Now()
	}
	m.employeesPH = append(m.employeesPH, e)
	return e, nil
}

func (m *Memory) ListPayPeriods(ctx context.Context) ([]domain.PayPeriod, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := append([]domain.PayPeriod(nil), m.payPeriods...)
	sort.Slice(out, func(i, j int) bool { return out[i].StartDate.After(out[j].StartDate) })
	return out, nil
}

func (m *Memory) CreatePayPeriod(ctx context.Context, p domain.PayPeriod) (domain.PayPeriod, error) {
	if strings.TrimSpace(p.Code) == "" {
		return domain.PayPeriod{}, fmt.Errorf("period code is required")
	}
	if p.Frequency == "" {
		p.Frequency = domain.PaySemiMonthly
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	p.ID = m.nextPayPeriodID
	m.nextPayPeriodID++
	m.payPeriods = append(m.payPeriods, p)
	return p, nil
}

func (m *Memory) DeletePayPeriod(ctx context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	idx := -1
	for i := range m.payPeriods {
		if m.payPeriods[i].ID == id {
			idx = i
			break
		}
	}
	if idx == -1 {
		return fmt.Errorf("pay period %d not found: %w", id, ErrPayPeriodNotFound)
	}
	for _, run := range m.payrollRuns {
		if run.PeriodID == id {
			return fmt.Errorf("cannot delete pay period %d: it has payroll runs; delete draft runs first: %w", id, ErrPayPeriodHasRuns)
		}
	}
	m.payPeriods = append(m.payPeriods[:idx], m.payPeriods[idx+1:]...)
	filtered := m.attendance[:0]
	for _, a := range m.attendance {
		if a.PeriodID != id {
			filtered = append(filtered, a)
		}
	}
	m.attendance = filtered
	return nil
}

func (m *Memory) ListPayrollRuns(ctx context.Context) ([]domain.PayrollRun, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.PayrollRun, 0, len(m.payrollRuns))
	for _, run := range m.payrollRuns {
		out = append(out, m.hydrateRunLocked(run))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (m *Memory) GetPayrollRun(ctx context.Context, id int64) (domain.PayrollRun, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, run := range m.payrollRuns {
		if run.ID == id {
			return m.hydrateRunLocked(run), nil
		}
	}
	return domain.PayrollRun{}, fmt.Errorf("payroll run %d not found", id)
}

func (m *Memory) CreatePayrollRun(ctx context.Context, periodID int64) (domain.PayrollRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var period domain.PayPeriod
	found := false
	for _, p := range m.payPeriods {
		if p.ID == periodID {
			period = p
			found = true
			break
		}
	}
	if !found {
		return domain.PayrollRun{}, fmt.Errorf("pay period %d not found: %w", periodID, ErrPayPeriodNotFound)
	}
	rules := payroll.DefaultPHRules()
	run := domain.PayrollRun{
		ID:          m.nextPayrollRunID,
		PeriodID:    period.ID,
		PeriodCode:  period.Code,
		Status:      domain.PayrollDraft,
		RuleVersion: rules.Version,
		CreatedAt:   time.Now(),
	}
	m.nextPayrollRunID++
	var lines []domain.Payslip
	for _, e := range m.employeesPH {
		if e.Status != "active" {
			continue
		}
		// Calendar-derived fallback when no attendance row exists (architect
		// amendment to Section4); payroll.Compute itself is unchanged.
		defs := m.attendanceDefaultsLocked(period, e)
		workDays, daysWorked := defs.WorkDays, defs.DaysWorked
		if workDays <= 0 {
			workDays = defaultWorkDaysFor(e.PayFrequency)
			daysWorked = workDays
		}
		for _, a := range m.attendance {
			if a.PeriodID == period.ID && a.EmployeeID == e.ID {
				if a.WorkDays > 0 {
					workDays = a.WorkDays
				}
				if a.DaysWorked >= 0 {
					daysWorked = a.DaysWorked
				}
				if daysWorked > workDays {
					daysWorked = workDays
				}
				break
			}
		}
		periodFactor := 1.0
		if e.PayFrequency == domain.PaySemiMonthly {
			periodFactor = 0.5
		}
		taxableAllow := int64(float64(e.TaxableAllowanceMonthly) * periodFactor)
		nontaxAllow := int64(float64(e.NontaxableAllowanceMonthly) * periodFactor)
		res := payroll.Compute(payroll.Input{BaseMonthly: e.BaseMonthly, PayFrequency: string(e.PayFrequency), WorkDays: workDays, DaysWorked: daysWorked, TaxableAllowance: taxableAllow, NontaxableAllowance: nontaxAllow}, rules)
		line := domain.Payslip{
			ID:                  m.nextPayslipID,
			RunID:               run.ID,
			EmployeeID:          e.ID,
			EmployeeCode:        e.Code,
			EmployeeName:        e.Name,
			Department:          e.Department,
			BaseMonthly:         e.BaseMonthly,
			DaysWorked:          daysWorked,
			WorkDays:            workDays,
			BasicPay:            res.BasicPay,
			TaxableAllowance:    res.TaxableAllowance,
			NontaxableAllowance: res.NontaxableAllowance,
			GrossPay:            res.Gross,
			SSSEmployee:         res.SSSEmployee,
			SSSEmployer:         res.SSSEmployer,
			PhilHealthEE:        res.PhilHealthEE,
			PhilHealthER:        res.PhilHealthER,
			PagIBIGEE:           res.PagIBIGEE,
			PagIBIGER:           res.PagIBIGER,
			WithholdingTax:      res.WithholdingTax,
			OtherDeductions:     res.OtherDeductions,
			NetPay:              res.Net,
			RuleVersion:         res.RuleVersion,
		}
		m.nextPayslipID++
		lines = append(lines, line)
		m.payslips = append(m.payslips, line)
	}
	run.Lines = lines
	run.Totals = totalPayslips(lines)
	m.payrollRuns = append(m.payrollRuns, run)
	return run, nil
}

func (m *Memory) FinalizePayrollRun(ctx context.Context, id int64) (domain.PayrollRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.payrollRuns {
		if m.payrollRuns[i].ID == id {
			m.payrollRuns[i].Status = domain.PayrollFinalized
			return m.hydrateRunLocked(m.payrollRuns[i]), nil
		}
	}
	return domain.PayrollRun{}, fmt.Errorf("payroll run %d not found", id)
}

func (m *Memory) DeletePayrollRun(ctx context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	idx := -1
	for i := range m.payrollRuns {
		if m.payrollRuns[i].ID == id {
			if m.payrollRuns[i].Status == domain.PayrollFinalized {
				return fmt.Errorf("cannot delete finalized payroll run")
			}
			idx = i
			break
		}
	}
	if idx == -1 {
		return fmt.Errorf("payroll run %d not found", id)
	}
	m.payrollRuns = append(m.payrollRuns[:idx], m.payrollRuns[idx+1:]...)
	filtered := m.payslips[:0]
	for _, p := range m.payslips {
		if p.RunID != id {
			filtered = append(filtered, p)
		}
	}
	m.payslips = filtered
	return nil
}

func (m *Memory) ListAttendance(ctx context.Context, periodID int64) ([]domain.AttendanceRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var period domain.PayPeriod
	for _, p := range m.payPeriods {
		if p.ID == periodID {
			period = p
			break
		}
	}
	if period.ID == 0 {
		return nil, fmt.Errorf("pay period %d not found: %w", periodID, ErrPayPeriodNotFound)
	}
	byEmp := map[int64]int{}
	for i, a := range m.attendance {
		if a.PeriodID == periodID {
			byEmp[a.EmployeeID] = i
		}
	}
	out := make([]domain.AttendanceRecord, 0, len(m.employeesPH))
	for _, e := range m.employeesPH {
		if e.Status != "active" {
			continue
		}
		idx, ok := byEmp[e.ID]
		if !ok {
			out = append(out, synthesizeAttendance(period, e, m.attendanceDefaultsLocked(period, e)))
			continue
		}
		rec := m.attendance[idx]
		if !rec.Pinned {
			// Unpinned rows always reflect the current calendar; persist refresh.
			applySnapshotDefaults(&rec, m.attendanceDefaultsLocked(period, e))
			rec.Source = AttendanceSourceCalendar
			m.attendance[idx] = rec
		}
		out = append(out, hydrateAttendanceLocked(rec, period, e))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].EmployeeName < out[j].EmployeeName })
	return out, nil
}

func (m *Memory) UpsertAttendance(ctx context.Context, a domain.AttendanceRecord) (domain.AttendanceRecord, error) {
	if a.PeriodID <= 0 || a.EmployeeID <= 0 {
		return domain.AttendanceRecord{}, fmt.Errorf("period and employee are required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var period domain.PayPeriod
	var emp domain.EmployeePH
	var periodFound, empFound bool
	for _, p := range m.payPeriods {
		if p.ID == a.PeriodID {
			period, periodFound = p, true
			break
		}
	}
	if !periodFound {
		return domain.AttendanceRecord{}, fmt.Errorf("pay period %d not found: %w", a.PeriodID, ErrPayPeriodNotFound)
	}
	for _, e := range m.employeesPH {
		if e.ID == a.EmployeeID {
			emp, empFound = e, true
			break
		}
	}
	if !empFound {
		return domain.AttendanceRecord{}, fmt.Errorf("employee %d not found: %w", a.EmployeeID, ErrEmployeeNotFound)
	}
	defs := m.attendanceDefaultsLocked(period, emp)
	normalized, err := normalizeAttendance(a, defs, emp.PayFrequency)
	if err != nil {
		return domain.AttendanceRecord{}, err
	}
	for i := range m.attendance {
		if m.attendance[i].PeriodID == a.PeriodID && m.attendance[i].EmployeeID == a.EmployeeID {
			normalized.ID = m.attendance[i].ID
			m.attendance[i] = normalized
			return hydrateAttendanceLocked(normalized, period, emp), nil
		}
	}
	normalized.ID = m.nextAttendanceID
	m.nextAttendanceID++
	m.attendance = append(m.attendance, normalized)
	return hydrateAttendanceLocked(normalized, period, emp), nil
}

func (m *Memory) UnpinAttendance(ctx context.Context, periodID, employeeID int64) (domain.AttendanceRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var period domain.PayPeriod
	var emp domain.EmployeePH
	var periodFound, empFound bool
	for _, p := range m.payPeriods {
		if p.ID == periodID {
			period, periodFound = p, true
			break
		}
	}
	if !periodFound {
		return domain.AttendanceRecord{}, fmt.Errorf("pay period %d not found: %w", periodID, ErrPayPeriodNotFound)
	}
	for _, e := range m.employeesPH {
		if e.ID == employeeID {
			emp, empFound = e, true
			break
		}
	}
	if !empFound {
		return domain.AttendanceRecord{}, fmt.Errorf("employee %d not found: %w", employeeID, ErrEmployeeNotFound)
	}
	defs := m.attendanceDefaultsLocked(period, emp)
	for i := range m.attendance {
		a := &m.attendance[i]
		if a.PeriodID == periodID && a.EmployeeID == employeeID {
			a.Pinned = false
			a.Source = AttendanceSourceCalendar
			a.OrgID = normalizeOrgID(emp.OrgID)
			applySnapshotDefaults(a, defs)
			return hydrateAttendanceLocked(*a, period, emp), nil
		}
	}
	// No row exists: return the synthesized default without inserting.
	return synthesizeAttendance(period, emp, defs), nil
}

func (m *Memory) hydrateRunLocked(run domain.PayrollRun) domain.PayrollRun {
	var lines []domain.Payslip
	for _, p := range m.payslips {
		if p.RunID == run.ID {
			lines = append(lines, p)
		}
	}
	sort.Slice(lines, func(i, j int) bool { return lines[i].EmployeeName < lines[j].EmployeeName })
	run.Lines = lines
	run.Totals = totalPayslips(lines)
	for _, p := range m.payPeriods {
		if p.ID == run.PeriodID {
			run.PeriodCode = p.Code
		}
	}
	return run
}

func totalPayslips(lines []domain.Payslip) domain.PayrollTotals {
	var t domain.PayrollTotals
	for _, p := range lines {
		t.Gross += p.GrossPay
		t.SSS += p.SSSEmployee
		t.PhilHealth += p.PhilHealthEE
		t.PagIBIG += p.PagIBIGEE
		t.Tax += p.WithholdingTax
		t.Deductions += p.SSSEmployee + p.PhilHealthEE + p.PagIBIGEE + p.WithholdingTax + p.OtherDeductions
		t.Net += p.NetPay
		t.EmployerSSS += p.SSSEmployer
		t.EmployerPH += p.PhilHealthER
		t.EmployerPI += p.PagIBIGER
	}
	return t
}
