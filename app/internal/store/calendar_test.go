package store

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"erp/internal/domain"
	"erp/internal/payroll"
)

func TestMemorySeededCalendar(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(true)

	schedules, err := m.ListWorkSchedules(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(schedules) != 1 {
		t.Fatalf("seeded schedules = %d, want 1", len(schedules))
	}
	s := schedules[0]
	if s.Name != "Standard (Mon-Fri)" || s.WorkDays != "1,2,3,4,5" || s.HoursPerDay != 8 || !s.IsDefault || !s.Active || s.OrgID != 1 {
		t.Fatalf("unexpected default schedule: %+v", s)
	}
	holidays, err := m.ListHolidays(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(holidays) != 2 {
		t.Fatalf("seeded holidays = %d, want 2", len(holidays))
	}
	if holidays[0].Date.Format("2006-01-02") != "2026-12-25" || holidays[0].Name != "Christmas Day" ||
		holidays[0].Kind != domain.HolidayKindRegular || holidays[0].Scope != domain.HolidayScopeNational {
		t.Fatalf("unexpected first holiday: %+v", holidays[0])
	}
	if holidays[1].Date.Format("2006-01-02") != "2026-12-30" || holidays[1].Name != "Rizal Day" {
		t.Fatalf("unexpected second holiday: %+v", holidays[1])
	}
	emps, err := m.ListEmployeesPH(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range emps {
		if e.OrgID != 1 || e.WorkScheduleID != 1 {
			t.Fatalf("seeded employee not assigned default schedule: %+v", e)
		}
	}
}

func TestMemoryListAttendanceCalendarDefaults(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(true)

	aRows, err := m.ListAttendance(ctx, 1) // 2026-12-A: Dec 1-15, Mon-Fri
	if err != nil {
		t.Fatal(err)
	}
	if len(aRows) != 3 {
		t.Fatalf("rows = %d, want 3", len(aRows))
	}
	for _, a := range aRows {
		if a.ID != 0 || a.ScheduledDays != 11 || a.PaidNotWorkedDays != 0 || a.WorkedDays != 11 ||
			a.WorkDays != 11 || a.DaysWorked != 11 || a.Source != AttendanceSourceCalendar ||
			a.Pinned {
			t.Fatalf("unexpected Dec A default: %+v", a)
		}
	}
	bRows, err := m.ListAttendance(ctx, 2) // 2026-12-B: Dec 16-31 with two regular holidays
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range bRows {
		if a.ID != 0 || a.ScheduledDays != 12 || a.PaidNotWorkedDays != 2 || a.WorkedDays != 10 ||
			a.WorkDays != 12 || a.DaysWorked != 12 || a.Source != AttendanceSourceCalendar || a.Pinned {
			t.Fatalf("unexpected Dec B default: %+v", a)
		}
	}
	if len(m.attendance) != 0 {
		t.Fatalf("GET inserted attendance rows: %+v", m.attendance)
	}
}

func TestMemoryPinnedAndUnpinAttendance(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(true)

	// Explicit save pins a manual snapshot of the breakdown counts.
	saved, err := m.UpsertAttendance(ctx, domain.AttendanceRecord{
		PeriodID: 2, EmployeeID: 1, ScheduledDays: 12, PaidNotWorkedDays: 2, WorkedDays: 9,
		Pinned: true, Note: "absent one scheduled day",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !saved.Pinned || saved.Source != AttendanceSourceManual ||
		saved.WorkDays != 12 || saved.DaysWorked != 11 || saved.Note != "absent one scheduled day" {
		t.Fatalf("unexpected pinned snapshot: %+v", saved)
	}
	// Calendar changes never alter pinned rows.
	if err := m.DeleteHoliday(ctx, 1); err != nil {
		t.Fatal(err)
	}
	rows, err := m.ListAttendance(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range rows {
		if a.EmployeeID != 1 {
			continue
		}
		if a.ScheduledDays != 12 || a.PaidNotWorkedDays != 2 || a.WorkedDays != 9 ||
			a.WorkDays != 12 || a.DaysWorked != 11 || !a.Pinned || a.Source != AttendanceSourceManual {
			t.Fatalf("pinned row changed by holiday delete: %+v", a)
		}
	}
	// Unpin resets to the current calendar (only Rizal Day remains  to  12/1/11, 12/12).
	unpinned, err := m.UnpinAttendance(ctx, 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	if unpinned.Pinned || unpinned.Source != AttendanceSourceCalendar ||
		unpinned.ScheduledDays != 12 || unpinned.PaidNotWorkedDays != 1 || unpinned.WorkedDays != 11 ||
		unpinned.WorkDays != 12 || unpinned.DaysWorked != 12 {
		t.Fatalf("unexpected unpinned defaults: %+v", unpinned)
	}
	// Another holiday change now refreshes the unpinned row automatically.
	if err := m.DeleteHoliday(ctx, 2); err != nil {
		t.Fatal(err)
	}
	rows, err = m.ListAttendance(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range rows {
		if a.EmployeeID != 1 {
			continue
		}
		if a.Pinned || a.Source != AttendanceSourceCalendar ||
			a.ScheduledDays != 12 || a.PaidNotWorkedDays != 0 || a.WorkedDays != 12 ||
			a.WorkDays != 12 || a.DaysWorked != 12 {
			t.Fatalf("unpinned row not refreshed: %+v", a)
		}
	}
}

func TestMemoryUnpinWithoutRowDoesNotInsert(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(true)
	a, err := m.UnpinAttendance(ctx, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != 0 || a.Pinned || a.Source != AttendanceSourceCalendar ||
		a.ScheduledDays != 12 || a.PaidNotWorkedDays != 2 || a.WorkedDays != 10 ||
		a.WorkDays != 12 || a.DaysWorked != 12 {
		t.Fatalf("unexpected synthesized unpin: %+v", a)
	}
	if len(m.attendance) != 0 {
		t.Fatalf("UnpinAttendance inserted a row: %+v", m.attendance)
	}
}

func TestMemoryUnpinnedRowsRefreshOnCalendarCRUD(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(true)
	// Unpinned programmatic upsert stores current calendar defaults.
	a, err := m.UpsertAttendance(ctx, domain.AttendanceRecord{
		PeriodID: 2, EmployeeID: 1, Pinned: false, Source: AttendanceSourceCalendar, Note: "keep me",
	})
	if err != nil {
		t.Fatal(err)
	}
	if a.Pinned || a.Source != AttendanceSourceCalendar ||
		a.ScheduledDays != 12 || a.PaidNotWorkedDays != 2 || a.WorkedDays != 10 {
		t.Fatalf("unexpected unpinned row: %+v", a)
	}
	// Deleting a holiday refreshes the unpinned row but preserves its note.
	if err := m.DeleteHoliday(ctx, 1); err != nil {
		t.Fatal(err)
	}
	var found domain.AttendanceRecord
	for _, row := range m.attendance {
		if row.EmployeeID == 1 && row.PeriodID == 2 {
			found = row
		}
	}
	if found.Pinned || found.Note != "keep me" || found.ScheduledDays != 12 || found.PaidNotWorkedDays != 1 || found.WorkedDays != 11 {
		t.Fatalf("calendar CRUD did not refresh unpinned row: %+v", found)
	}
	// Assigning a different employee schedule also refreshes the unpinned row.
	s, err := m.UpsertWorkSchedule(ctx, domain.WorkSchedule{
		Name: "Weekend", WorkDays: "6,7", Active: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetEmployeeWorkSchedule(ctx, 1, s.ID); err != nil {
		t.Fatal(err)
	}
	rows, err := m.ListAttendance(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.EmployeeID != 1 {
			continue
		}
		if row.ScheduledDays != 4 || row.PaidNotWorkedDays != 0 || row.WorkDays != 4 {
			t.Fatalf("schedule assignment did not refresh defaults: %+v", row)
		}
	}
}

func TestMemoryLegacyUpsertAttendancePath(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(true)
	rec, err := m.UpsertAttendance(ctx, domain.AttendanceRecord{
		PeriodID: 2, EmployeeID: 2, WorkDays: 11, DaysWorked: 5.375,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !rec.Pinned || rec.Source != AttendanceSourceManual ||
		rec.ScheduledDays != 11 || rec.PaidNotWorkedDays != 0 || rec.WorkedDays != 5.375 ||
		rec.WorkDays != 11 || rec.DaysWorked != 5.375 {
		t.Fatalf("unexpected legacy snapshot: %+v", rec)
	}
	// Guards still reject bad input without mutating the stored row.
	for _, bad := range []domain.AttendanceRecord{
		{PeriodID: 2, EmployeeID: 2, WorkDays: math.NaN(), DaysWorked: 1},
		{PeriodID: 2, EmployeeID: 2, WorkDays: 367, DaysWorked: 1},
		{PeriodID: 2, EmployeeID: 2, WorkDays: 11, DaysWorked: 12},
		{PeriodID: 2, EmployeeID: 2, WorkDays: 11, DaysWorked: -1},
		{PeriodID: 2, EmployeeID: 2, ScheduledDays: 10, PaidNotWorkedDays: 2, WorkedDays: 9, Pinned: true},
		{PeriodID: 2, EmployeeID: 2, ScheduledDays: 12, PaidNotWorkedDays: 2, WorkedDays: 11, Pinned: false},
	} {
		if _, err := m.UpsertAttendance(ctx, bad); err == nil {
			t.Fatalf("expected error for %+v", bad)
		}
	}
	if len(m.attendance) != 1 || m.attendance[0].WorkDays != 11 || m.attendance[0].DaysWorked != 5.375 {
		t.Fatalf("rejected writes mutated attendance: %+v", m.attendance)
	}
}

func TestMemoryBackfillLegacyAttendance(t *testing.T) {
	m := NewMemory(true)
	m.attendance = []domain.AttendanceRecord{
		{ID: 1, PeriodID: 1, EmployeeID: 1, WorkDays: 11, DaysWorked: 5},
	}
	m.backfillLegacyAttendanceLocked()
	a := m.attendance[0]
	if !a.Pinned || a.Source != AttendanceSourceLegacy ||
		a.ScheduledDays != 11 || a.PaidNotWorkedDays != 0 || a.WorkedDays != 5 {
		t.Fatalf("unexpected backfill result: %+v", a)
	}
}

func TestMemoryCreatePayrollRunCalendarAndStoredAttendance(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(true)

	// No saved row: calendar-derived fallback for Dec B is 12/12.
	run, err := m.CreatePayrollRun(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range run.Lines {
		if l.WorkDays != 12 || l.DaysWorked != 12 || l.BasicPay != l.BaseMonthly/2 {
			t.Fatalf("unexpected Dec B fallback payslip: %+v", l)
		}
	}
	// Dec A has no holidays: 11/11.
	runA, err := m.CreatePayrollRun(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range runA.Lines {
		if l.WorkDays != 11 || l.DaysWorked != 11 || l.BasicPay != l.BaseMonthly/2 {
			t.Fatalf("unexpected Dec A fallback payslip: %+v", l)
		}
	}
	// Stored attendance takes precedence (absent one scheduled day: 11/12).
	if _, err := m.UpsertAttendance(ctx, domain.AttendanceRecord{
		PeriodID: 2, EmployeeID: 2, ScheduledDays: 12, PaidNotWorkedDays: 2, WorkedDays: 9, Pinned: true,
	}); err != nil {
		t.Fatal(err)
	}
	run2, err := m.CreatePayrollRun(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range run2.Lines {
		wantDW, wantWD := 12.0, 12.0
		if l.EmployeeID == 2 {
			wantDW, wantWD = 11.0, 12.0
		}
		if l.DaysWorked != wantDW || l.WorkDays != wantWD {
			t.Fatalf("unexpected stored-attendance payslip: %+v, want %v/%v", l, wantDW, wantWD)
		}
	}
}

func TestMemoryHolidayAndScheduleCRUD(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(true)

	if _, err := m.UpsertHoliday(ctx, domain.Holiday{}); err == nil {
		t.Fatal("expected validation error for empty holiday")
	}
	if _, err := m.UpsertHoliday(ctx, domain.Holiday{Date: date(2026, 12, 24), Name: "Bad", Kind: "unknown"}); err == nil {
		t.Fatal("expected validation error for invalid holiday kind")
	}
	if _, err := m.UpsertHoliday(ctx, domain.Holiday{Date: date(2026, 12, 24), Name: "Bad", Scope: "local"}); err == nil {
		t.Fatal("expected validation error for invalid holiday scope")
	}
	h, err := m.UpsertHoliday(ctx, domain.Holiday{Date: date(2026, 12, 24), Name: "Special Day"})
	if err != nil {
		t.Fatal(err)
	}
	if h.ID == 0 || h.OrgID != 1 || h.Kind != domain.HolidayKindRegular ||
		h.Scope != domain.HolidayScopeNational || h.Date.Location() != time.UTC {
		t.Fatalf("unexpected holiday defaults: %+v", h)
	}
	if _, err := m.UpsertHoliday(ctx, domain.Holiday{Date: date(2026, 12, 24), Name: "Special Day"}); err == nil {
		t.Fatal("expected duplicate holiday error")
	}
	h.Active = false
	updated, err := m.UpsertHoliday(ctx, h)
	if err != nil || updated.ID != h.ID || updated.Active || !updated.CreatedAt.Equal(h.CreatedAt) {
		t.Fatalf("unexpected holiday update: %+v, err=%v", updated, err)
	}
	if err := m.DeleteHoliday(ctx, h.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteHoliday(ctx, h.ID); !errors.Is(err, ErrHolidayNotFound) {
		t.Fatalf("expected ErrHolidayNotFound, got %v", err)
	}

	if _, err := m.UpsertWorkSchedule(ctx, domain.WorkSchedule{}); err == nil {
		t.Fatal("expected validation error for empty schedule name")
	}
	if _, err := m.UpsertWorkSchedule(ctx, domain.WorkSchedule{Name: "Bad Days", WorkDays: "1,8"}); err == nil {
		t.Fatal("expected validation error for invalid work days CSV")
	}
	if _, err := m.UpsertWorkSchedule(ctx, domain.WorkSchedule{Name: "Bad Hours", WorkDays: "1,2", HoursPerDay: 25}); err == nil {
		t.Fatal("expected validation error for hours per day > 24")
	}
	if err := m.DeleteWorkSchedule(ctx, 1); !errors.Is(err, ErrWorkScheduleInUse) {
		t.Fatalf("expected ErrWorkScheduleInUse, got %v", err)
	}
	s, err := m.UpsertWorkSchedule(ctx, domain.WorkSchedule{Name: "Rotating", WorkDays: "3, 1, 2", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	if s.WorkDays != "1,2,3" || s.HoursPerDay != 8 || s.OrgID != 1 {
		t.Fatalf("unexpected schedule defaults: %+v", s)
	}
	if _, err := m.UpsertWorkSchedule(ctx, domain.WorkSchedule{Name: "Rotating", WorkDays: "1", Active: true}); err == nil {
		t.Fatal("expected duplicate schedule error")
	}
	if _, err := m.GetWorkSchedule(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.GetWorkSchedule(ctx, 9999); !errors.Is(err, ErrWorkScheduleNotFound) {
		t.Fatalf("expected ErrWorkScheduleNotFound, got %v", err)
	}
	schedules, err := m.ListWorkSchedules(ctx, 0)
	if err != nil || len(schedules) != 2 || schedules[0].Name != "Standard (Mon-Fri)" ||
		!schedules[0].IsDefault || schedules[1].Name != "Rotating" {
		t.Fatalf("unexpected schedules: %+v, err=%v", schedules, err)
	}
	if _, err := m.SetEmployeeWorkSchedule(ctx, 1, s.ID); err != nil {
		t.Fatal(err)
	}
	emp, err := m.SetEmployeeWorkSchedule(ctx, 1, 0)
	if err != nil || emp.WorkScheduleID != 0 {
		t.Fatalf("expected schedule cleared, got %+v, err=%v", emp, err)
	}
	if _, err := m.SetEmployeeWorkSchedule(ctx, 999, 0); err == nil {
		t.Fatal("expected error for unknown employee")
	}
	if _, err := m.SetEmployeeWorkSchedule(ctx, 1, 9999); !errors.Is(err, ErrWorkScheduleNotFound) {
		t.Fatalf("expected ErrWorkScheduleNotFound, got %v", err)
	}
	if err := m.DeleteWorkSchedule(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteWorkSchedule(ctx, s.ID); !errors.Is(err, ErrWorkScheduleNotFound) {
		t.Fatalf("expected ErrWorkScheduleNotFound, got %v", err)
	}
}

func TestMemoryUpsertUnknownHolidayAndScheduleIDs(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(true)
	holidaysBefore, _ := m.ListHolidays(ctx, 1)
	schedulesBefore, _ := m.ListWorkSchedules(ctx, 1)

	_, err := m.UpsertHoliday(ctx, domain.Holiday{ID: 999, Date: date(2026, 12, 24), Name: "Ghost"})
	if !errors.Is(err, ErrHolidayNotFound) {
		t.Fatalf("expected ErrHolidayNotFound, got %v", err)
	}
	_, err = m.UpsertWorkSchedule(ctx, domain.WorkSchedule{ID: 999, Name: "Ghost", WorkDays: "1,2", Active: true})
	if !errors.Is(err, ErrWorkScheduleNotFound) {
		t.Fatalf("expected ErrWorkScheduleNotFound, got %v", err)
	}
	holidaysAfter, _ := m.ListHolidays(ctx, 1)
	schedulesAfter, _ := m.ListWorkSchedules(ctx, 1)
	if len(holidaysAfter) != len(holidaysBefore) || len(schedulesAfter) != len(schedulesBefore) {
		t.Fatalf("unknown-ID upsert inserted rows: holidays %d to %d, schedules %d to %d",
			len(holidaysBefore), len(holidaysAfter), len(schedulesBefore), len(schedulesAfter))
	}
}

func TestValidateDefaultsActiveOnCreate(t *testing.T) {
	h, err := validateHoliday(domain.Holiday{Date: date(2026, 12, 24), Name: "New"})
	if err != nil || !h.Active {
		t.Fatalf("create holiday should default Active=true: %+v, err=%v", h, err)
	}
	h.ID = 7
	h.Active = false
	h, err = validateHoliday(h)
	if err != nil || h.Active {
		t.Fatalf("update holiday should honor Active=false: %+v, err=%v", h, err)
	}
	s, err := validateWorkSchedule(domain.WorkSchedule{Name: "New", WorkDays: "1,2"})
	if err != nil || !s.Active {
		t.Fatalf("create schedule should default Active=true: %+v, err=%v", s, err)
	}
	s.ID = 7
	s.Active = false
	s, err = validateWorkSchedule(s)
	if err != nil || s.Active {
		t.Fatalf("update schedule should honor Active=false: %+v, err=%v", s, err)
	}
}

func TestNormalizeAttendancePinsSubmittedCounts(t *testing.T) {
	defs := payroll.AttendanceDefaults{ScheduledDays: 12, PaidNotWorkedDays: 2, WorkedDays: 10, WorkDays: 12, DaysWorked: 12}
	for _, tc := range []domain.AttendanceRecord{
		{PeriodID: 2, EmployeeID: 1, ScheduledDays: 12, PaidNotWorkedDays: 2, WorkedDays: 9, Pinned: false},
		{PeriodID: 2, EmployeeID: 1, ScheduledDays: 12, PaidNotWorkedDays: 0, WorkedDays: 11, Source: AttendanceSourceCalendar},
		{PeriodID: 2, EmployeeID: 1, WorkDays: 11, DaysWorked: 5.375, Pinned: false},
		{PeriodID: 2, EmployeeID: 1, WorkDays: 11, DaysWorked: 5.375, Source: AttendanceSourceManual},
	} {
		got, err := normalizeAttendance(tc, defs, domain.PaySemiMonthly)
		if err != nil {
			t.Fatalf("unexpected error for %+v: %v", tc, err)
		}
		if !got.Pinned || got.Source != AttendanceSourceManual {
			t.Fatalf("submitted counts not pinned manual: %+v", got)
		}
		if got.DaysWorked > got.WorkDays {
			t.Fatalf("invariant violated: %+v", got)
		}
	}
	// No submitted day values  to  unpinned calendar defaults.
	for _, tc := range []domain.AttendanceRecord{
		{PeriodID: 2, EmployeeID: 1, Pinned: false},
		{PeriodID: 2, EmployeeID: 1, Pinned: false, Source: AttendanceSourceCalendar, Note: "keep"},
	} {
		got, err := normalizeAttendance(tc, defs, domain.PaySemiMonthly)
		if err != nil {
			t.Fatal(err)
		}
		if got.Pinned || got.Source != AttendanceSourceCalendar || got.WorkDays != 12 || got.DaysWorked != 12 || got.Note != tc.Note {
			t.Fatalf("expected unpinned calendar defaults, got %+v", got)
		}
	}
}

func TestDefaultsOrFrequencyFallback(t *testing.T) {
	empty := defaultsOrFrequency(payroll.AttendanceDefaults{}, domain.PaySemiMonthly)
	if empty.ScheduledDays != 11 || empty.WorkDays != 11 || empty.DaysWorked != 11 {
		t.Fatalf("semi-monthly fallback = %+v", empty)
	}
	monthly := defaultsOrFrequency(payroll.AttendanceDefaults{}, domain.PayMonthly)
	if monthly.ScheduledDays != 22 || monthly.WorkDays != 22 || monthly.DaysWorked != 22 {
		t.Fatalf("monthly fallback = %+v", monthly)
	}
	cal := payroll.AttendanceDefaults{ScheduledDays: 12, PaidNotWorkedDays: 1, WorkedDays: 11, WorkDays: 12, DaysWorked: 12}
	if got := defaultsOrFrequency(cal, domain.PayMonthly); got != cal {
		t.Fatalf("positive calendar defaults modified: %+v", got)
	}
}

func TestMemoryZeroCalendarFallsBackToFrequency(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(true)
	m.holidays = nil
	// A weekend-only pay period with Mon-Fri schedule yields zero scheduled days.
	m.payPeriods = append(m.payPeriods, domain.PayPeriod{
		ID: 3, Code: "2026-12-WE", StartDate: date(2026, 12, 19), EndDate: date(2026, 12, 20),
		Frequency: domain.PaySemiMonthly,
	})
	rows, err := m.ListAttendance(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range rows {
		if a.WorkDays != 11 || a.DaysWorked != 11 {
			t.Fatalf("zero-calendar synthesis should use 11/11: %+v", a)
		}
	}
	run, err := m.CreatePayrollRun(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range run.Lines {
		if l.WorkDays != 11 || l.DaysWorked != 11 {
			t.Fatalf("zero-calendar payslip should use 11/11: %+v", l)
		}
	}
}

func TestMemoryOrgDefaultScheduleResolution(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(true)
	weekend, err := m.UpsertWorkSchedule(ctx, domain.WorkSchedule{
		Name: "Weekend", WorkDays: "6,7", IsDefault: true, Active: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	schedules, err := m.ListWorkSchedules(ctx, 1)
	if err != nil || len(schedules) != 2 || !schedules[0].IsDefault || schedules[0].ID != weekend.ID {
		t.Fatalf("expected default schedule first: %+v, err=%v", schedules, err)
	}
	if schedules[1].IsDefault {
		t.Fatalf("previous default was not cleared: %+v", schedules[1])
	}
	// Employee 1 has explicit Mon-Fri assignment; employee 2 follows org default.
	if _, err := m.SetEmployeeWorkSchedule(ctx, 2, 0); err != nil {
		t.Fatal(err)
	}
	rows, err := m.ListAttendance(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range rows {
		want := 12.0
		if a.EmployeeID == 2 {
			want = 4
		}
		if a.WorkDays != want {
			t.Fatalf("employee %d WorkDays = %v, want %v: %+v", a.EmployeeID, a.WorkDays, want, a)
		}
	}
}
