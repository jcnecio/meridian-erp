package store

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"erp/internal/domain"
)

func domainCustomer(name string) domain.Customer {
	return domain.Customer{Name: name}
}

func TestMemoryDashboard(t *testing.T) {
	m := NewMemory(true)
	d, err := m.Dashboard(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if d.RevenueCents != 320500 {
		t.Errorf("revenue = %d, want 320500", d.RevenueCents)
	}
	if d.OutstandingCents != 245000 {
		t.Errorf("outstanding = %d, want 245000", d.OutstandingCents)
	}
	if d.OpenOrders != 3 {
		t.Errorf("open orders = %d, want 3", d.OpenOrders)
	}
	if d.LowStockItems != 2 {
		t.Errorf("low stock = %d, want 2", d.LowStockItems)
	}
}

func TestMemoryAdjustStock(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(true)

	it, err := m.AdjustStock(ctx, 2, 10, "test")
	if err != nil {
		t.Fatal(err)
	}
	if it.OnHand != 18 {
		t.Errorf("on hand = %d, want 18", it.OnHand)
	}

	moves, err := m.ListStockMovements(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(moves) != 4 {
		t.Fatalf("movements = %d, want 4", len(moves))
	}
	if moves[0].Reason != "test" || moves[0].Delta != 10 {
		t.Errorf("latest movement = %+v", moves[0])
	}

	if _, err := m.AdjustStock(ctx, 2, -100, "clamp"); err != nil {
		t.Fatal(err)
	}
	items, _ := m.ListItems(ctx, "SKU-102")
	if items[0].OnHand != 0 {
		t.Errorf("on hand after clamp = %d, want 0", items[0].OnHand)
	}
}

func TestMemoryCreateCustomer(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(false)

	if _, err := m.CreateCustomer(ctx, domainCustomer("")); err == nil {
		t.Fatal("expected error for empty name")
	}
	c, err := m.CreateCustomer(ctx, domainCustomer("New Co"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Code == "" || c.ID == 0 {
		t.Fatalf("customer not populated: %+v", c)
	}
	list, _ := m.ListCustomers(ctx, "new co")
	if len(list) != 1 {
		t.Fatalf("search = %d results, want 1", len(list))
	}
}

func TestMemorySearch(t *testing.T) {
	m := NewMemory(true)
	ctx := context.Background()

	customers, _ := m.ListCustomers(ctx, "austin")
	if len(customers) != 1 || customers[0].Name != "Bluebird Foods" {
		t.Errorf("customer search = %+v", customers)
	}
	items, _ := m.ListItems(ctx, "skU-10")
	if len(items) != 5 {
		t.Errorf("item search = %d, want 5", len(items))
	}
}

func TestMemoryPayrollPH(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(true)

	emps, err := m.ListEmployeesPH(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(emps) != 3 {
		t.Fatalf("employees = %d, want 3", len(emps))
	}

	periods, err := m.ListPayPeriods(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(periods) < 2 {
		t.Fatalf("periods = %d, want >=2", len(periods))
	}

	run, err := m.CreatePayrollRun(ctx, periods[1].ID) // older/known id
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != domain.PayrollDraft {
		t.Fatalf("status=%s", run.Status)
	}
	if len(run.Lines) != 3 {
		t.Fatalf("lines=%d", len(run.Lines))
	}
	if run.Totals.Gross <= 0 || run.Totals.Net <= 0 {
		t.Fatalf("totals=%+v", run.Totals)
	}
	if run.Totals.Net >= run.Totals.Gross {
		t.Fatalf("net should be < gross: %+v", run.Totals)
	}
	if run.Totals.SSS <= 0 || run.Totals.PhilHealth <= 0 || run.Totals.PagIBIG <= 0 {
		t.Fatalf("missing statutory: %+v", run.Totals)
	}
	if run.RuleVersion == "" {
		t.Fatal("missing rule version")
	}

	// deterministic: recompute same period creates another run with same totals
	run2, err := m.CreatePayrollRun(ctx, periods[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if run2.Totals != run.Totals {
		t.Fatalf("non-deterministic totals: %+v vs %+v", run2.Totals, run.Totals)
	}

	final, err := m.FinalizePayrollRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if final.Status != domain.PayrollFinalized {
		t.Fatalf("status=%s", final.Status)
	}
	got, err := m.GetPayrollRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.PayrollFinalized {
		t.Fatalf("persisted status=%s", got.Status)
	}
	if len(got.Lines) != 3 {
		t.Fatalf("lines=%d", len(got.Lines))
	}
}

func TestMemoryPayrollAttendanceProration(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(true)
	periods, _ := m.ListPayPeriods(ctx)
	_, err := m.UpsertAttendance(ctx, domain.AttendanceRecord{PeriodID: periods[1].ID, EmployeeID: 2, WorkDays: 11, DaysWorked: 5})
	if err != nil {
		t.Fatal(err)
	}
	run, err := m.CreatePayrollRun(ctx, periods[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	var jonas domain.Payslip
	for _, l := range run.Lines {
		if l.EmployeeCode == "E-1002" {
			jonas = l
		}
	}
	if jonas.EmployeeCode == "" {
		t.Fatal("missing Jonas payslip")
	}
	if jonas.DaysWorked != 5.0 {
		t.Fatalf("days worked=%v", jonas.DaysWorked)
	}
	if jonas.WorkDays != 11.0 {
		t.Fatalf("work days=%v", jonas.WorkDays)
	}
	if jonas.BasicPay >= 1500000 {
		t.Fatalf("expected prorated basic pay, got %d", jonas.BasicPay)
	}
}

func TestMemoryPayrollCreatePeriod(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(false)
	p, err := m.CreatePayPeriod(ctx, domain.PayPeriod{Code: "2027-01-A", StartDate: date(2027, 1, 1), EndDate: date(2027, 1, 15), PayDate: date(2027, 1, 15), Frequency: domain.PaySemiMonthly})
	if err != nil {
		t.Fatal(err)
	}
	if p.ID == 0 {
		t.Fatal("expected id")
	}
	if _, err := m.CreatePayPeriod(ctx, domain.PayPeriod{}); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestMemoryDeletePayPeriod(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(true)
	if _, err := m.UpsertAttendance(ctx, domain.AttendanceRecord{PeriodID: 1, EmployeeID: 1, WorkDays: 11, DaysWorked: 11}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.UpsertAttendance(ctx, domain.AttendanceRecord{PeriodID: 2, EmployeeID: 1, WorkDays: 11, DaysWorked: 8}); err != nil {
		t.Fatal(err)
	}

	// unused period deletes cleanly and cascades its attendance rows
	if err := m.DeletePayPeriod(ctx, 2); err != nil {
		t.Fatal(err)
	}
	periods, err := m.ListPayPeriods(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(periods) != 1 || periods[0].ID != 1 {
		t.Fatalf("periods after delete = %+v", periods)
	}
	for _, a := range m.attendance {
		if a.PeriodID == 2 {
			t.Fatalf("attendance for deleted period remains: %+v", a)
		}
	}
	if len(m.attendance) != 1 {
		t.Fatalf("attendance rows = %d, want 1", len(m.attendance))
	}
	if err := m.DeletePayPeriod(ctx, 2); !errors.Is(err, ErrPayPeriodNotFound) {
		t.Fatalf("expected ErrPayPeriodNotFound, got %v", err)
	}

	// draft run blocks deletion
	run, err := m.CreatePayrollRun(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.DeletePayPeriod(ctx, 1); !errors.Is(err, ErrPayPeriodHasRuns) || !strings.Contains(err.Error(), "payroll runs") {
		t.Fatalf("expected blocked by draft run, got %v", err)
	}

	// finalized run also blocks deletion
	if _, err := m.FinalizePayrollRun(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.DeletePayPeriod(ctx, 1); !errors.Is(err, ErrPayPeriodHasRuns) || !strings.Contains(err.Error(), "payroll runs") {
		t.Fatalf("expected blocked by finalized run, got %v", err)
	}

	// deleting a draft run first permits deleting its period
	p, err := m.CreatePayPeriod(ctx, domain.PayPeriod{Code: "2027-01-A", StartDate: date(2027, 1, 1), EndDate: date(2027, 1, 15), PayDate: date(2027, 1, 15), Frequency: domain.PaySemiMonthly})
	if err != nil {
		t.Fatal(err)
	}
	draft, err := m.CreatePayrollRun(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.DeletePayPeriod(ctx, p.ID); !errors.Is(err, ErrPayPeriodHasRuns) || !strings.Contains(err.Error(), "payroll runs") {
		t.Fatalf("expected blocked by draft run, got %v", err)
	}
	if err := m.DeletePayrollRun(ctx, draft.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.DeletePayPeriod(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
}

func TestMemoryUpsertAttendanceGuards(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(true)
	valid := domain.AttendanceRecord{PeriodID: 1, EmployeeID: 1, WorkDays: 11, DaysWorked: 5.375}
	if _, err := m.UpsertAttendance(ctx, valid); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		rec  domain.AttendanceRecord
	}{
		{"NaN work days", domain.AttendanceRecord{PeriodID: 1, EmployeeID: 1, WorkDays: math.NaN(), DaysWorked: 1}},
		{"Inf work days", domain.AttendanceRecord{PeriodID: 1, EmployeeID: 1, WorkDays: math.Inf(1), DaysWorked: 1}},
		{"NaN days worked", domain.AttendanceRecord{PeriodID: 1, EmployeeID: 1, WorkDays: 11, DaysWorked: math.NaN()}},
		{"Inf days worked", domain.AttendanceRecord{PeriodID: 1, EmployeeID: 1, WorkDays: 11, DaysWorked: math.Inf(-1)}},
		{"work days over 366", domain.AttendanceRecord{PeriodID: 1, EmployeeID: 1, WorkDays: 367, DaysWorked: 5}},
		{"worked over scheduled", domain.AttendanceRecord{PeriodID: 1, EmployeeID: 1, WorkDays: 11, DaysWorked: 11.125}},
		{"negative worked", domain.AttendanceRecord{PeriodID: 1, EmployeeID: 1, WorkDays: 11, DaysWorked: -0.125}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := m.UpsertAttendance(ctx, tc.rec); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
			if len(m.attendance) != 1 || m.attendance[0].DaysWorked != valid.DaysWorked || m.attendance[0].WorkDays != valid.WorkDays {
				t.Fatalf("rejected write mutated attendance: %+v", m.attendance)
			}
		})
	}
}

func TestMemoryAttendanceDefaultWorkDaysByFrequency(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(true)

	semi, err := m.UpsertAttendance(ctx, domain.AttendanceRecord{PeriodID: 1, EmployeeID: 1, WorkDays: 0, DaysWorked: 5})
	if err != nil {
		t.Fatal(err)
	}
	if semi.WorkDays != 11 {
		t.Fatalf("semi-monthly default work days = %v, want 11", semi.WorkDays)
	}

	emp, err := m.UpsertEmployeePH(ctx, domain.EmployeePH{Code: "E-2001", Name: "Monthly Sample", Status: "active", PayFrequency: domain.PayMonthly})
	if err != nil {
		t.Fatal(err)
	}
	monthly, err := m.UpsertAttendance(ctx, domain.AttendanceRecord{PeriodID: 1, EmployeeID: emp.ID, WorkDays: 0, DaysWorked: 20})
	if err != nil {
		t.Fatal(err)
	}
	if monthly.WorkDays != 22 {
		t.Fatalf("monthly default work days = %v, want 22", monthly.WorkDays)
	}
	if _, err := m.UpsertAttendance(ctx, domain.AttendanceRecord{PeriodID: 1, EmployeeID: emp.ID, WorkDays: -1, DaysWorked: 23}); err == nil {
		t.Fatal("expected error when worked exceeds frequency default")
	}
}

func TestMemoryOrphanAttendanceRejected(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(true)
	if err := m.DeletePayPeriod(ctx, 2); err != nil {
		t.Fatal(err)
	}
	_, err := m.UpsertAttendance(ctx, domain.AttendanceRecord{PeriodID: 2, EmployeeID: 1, WorkDays: 11, DaysWorked: 5})
	if !errors.Is(err, ErrPayPeriodNotFound) || !strings.Contains(err.Error(), "pay period 2 not found") {
		t.Fatalf("expected ErrPayPeriodNotFound for deleted period, got %v", err)
	}
	_, err = m.UpsertAttendance(ctx, domain.AttendanceRecord{PeriodID: 1, EmployeeID: 999, WorkDays: 11, DaysWorked: 5})
	if err == nil || !strings.Contains(err.Error(), "employee 999 not found") {
		t.Fatalf("expected unknown employee error, got %v", err)
	}
	if len(m.attendance) != 0 {
		t.Fatalf("orphan attendance written: %+v", m.attendance)
	}
}
