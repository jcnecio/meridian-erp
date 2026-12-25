package payroll

import (
	"reflect"
	"testing"
	"time"
)

func calDate(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func TestDefaultCalendarPolicy(t *testing.T) {
	p := DefaultCalendarPolicy()
	if !p.RegularHolidayPaid || p.SpecialNonWorkingPaid {
		t.Fatalf("unexpected policy flags: %+v", p)
	}
	want := []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday}
	if !reflect.DeepEqual(p.FallbackWorkDays, want) {
		t.Fatalf("fallback days = %v, want %v", p.FallbackWorkDays, want)
	}
}

func TestParseFormatWorkDays(t *testing.T) {
	days, err := ParseWorkDays("1,2,3,4,5")
	if err != nil {
		t.Fatal(err)
	}
	if got := FormatWorkDays(days); got != "1,2,3,4,5" {
		t.Fatalf("format = %q", got)
	}
	sorted, err := ParseWorkDays("7, 3, 1, 5")
	if err != nil {
		t.Fatal(err)
	}
	if got := FormatWorkDays(sorted); got != "1,3,5,7" {
		t.Fatalf("normalized format = %q, want 1,3,5,7", got)
	}
	if got := FormatWorkDays([]time.Weekday{time.Sunday, time.Monday, time.Monday, time.Friday}); got != "1,5,7" {
		t.Fatalf("format dedupe/sort = %q, want 1,5,7", got)
	}
	for _, raw := range []string{"", "0", "8", "1,1", "1,,2", "mon", "-1", "1.5"} {
		if _, err := ParseWorkDays(raw); err == nil {
			t.Errorf("expected error for %q", raw)
		}
	}
}

// TestBuildCalendarDecemberB covers the locked worked example: Dec 16-31,
// Mon-Fri, Christmas (Dec 25) and Rizal Day (Dec 30) regular holidays.
func TestBuildCalendarDecemberB(t *testing.T) {
	workDays, err := ParseWorkDays("1,2,3,4,5")
	if err != nil {
		t.Fatal(err)
	}
	holidays := []CalendarHoliday{
		{ID: 1, Date: calDate(2026, 12, 25), Name: "Christmas Day", Kind: "regular", Scope: "national", Active: true},
		{ID: 2, Date: calDate(2026, 12, 30), Name: "Rizal Day", Kind: "regular", Scope: "national", Active: true},
	}
	b, err := BuildCalendar(calDate(2026, 12, 16), calDate(2026, 12, 31), workDays, holidays, DefaultCalendarPolicy())
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Days) != 16 {
		t.Fatalf("days = %d, want 16", len(b.Days))
	}
	if b.ScheduledDays != 12 || b.PaidNotWorkedDays != 2 ||
		b.WorkDays != 12 || b.DefaultWorkedDays != 10 || b.DefaultDaysWorked != 12 {
		t.Fatalf("unexpected totals: %+v", b)
	}
	defs := b.Defaults()
	if defs.ScheduledDays != 12 || defs.PaidNotWorkedDays != 2 ||
		defs.WorkedDays != 10 || defs.WorkDays != 12 || defs.DaysWorked != 12 {
		t.Fatalf("unexpected defaults: %+v", defs)
	}
	for _, dayOffset := range []int{25 - 16, 30 - 16} {
		d := b.Days[dayOffset]
		if d.DayType != DayRegularHoliday || !d.Scheduled || !d.PaidNotWorked || d.HolidayName == "" || d.HolidayID == 0 {
			t.Fatalf("holiday day = %+v", d)
		}
	}
	if b.Days[26-16].DayType != DayRestDay || b.Days[26-16].Scheduled {
		t.Fatalf("Saturday should be a rest day: %+v", b.Days[26-16])
	}

	// Absent one normal day: 11/12.
	absent := defs
	absent.WorkedDays--
	absent.DaysWorked = absent.WorkedDays + absent.PaidNotWorkedDays
	if absent.DaysWorked != 11 || absent.WorkDays != 12 {
		t.Fatalf("absent one day = %+v, want 11/12", absent)
	}

	// With RegularHolidayPaid=false, both holidays stay in S but are unpaid.
	p := DefaultCalendarPolicy()
	p.RegularHolidayPaid = false
	unpaid, err := BuildCalendar(calDate(2026, 12, 16), calDate(2026, 12, 31), workDays, holidays, p)
	if err != nil {
		t.Fatal(err)
	}
	if unpaid.ScheduledDays != 12 || unpaid.PaidNotWorkedDays != 0 || unpaid.WorkDays != 12 ||
		unpaid.DefaultWorkedDays != 10 || unpaid.DefaultDaysWorked != 10 {
		t.Fatalf("unpaid regular holiday totals: %+v", unpaid)
	}
}

func TestBuildCalendarSpecialHolidays(t *testing.T) {
	workDays, _ := ParseWorkDays("1,2,3,4,5")
	policy := DefaultCalendarPolicy()
	holidays := []CalendarHoliday{
		{ID: 1, Date: calDate(2026, 12, 24), Name: "Special Non-Working", Kind: "special_nonworking", Scope: "national", Active: true},
		{ID: 2, Date: calDate(2026, 12, 25), Name: "Special Working", Kind: "special_working", Scope: "national", Active: true},
		{ID: 3, Date: calDate(2026, 12, 26), Name: "Weekend Regular", Kind: "regular", Scope: "national", Active: true},
		{ID: 4, Date: calDate(2026, 12, 27), Name: "Weekend Special Working", Kind: "special_working", Scope: "national", Active: true},
	}
	b, err := BuildCalendar(calDate(2026, 12, 16), calDate(2026, 12, 31), workDays, holidays, policy)
	if err != nil {
		t.Fatal(err)
	}
	if b.ScheduledDays != 12 || b.PaidNotWorkedDays != 0 || b.WorkDays != 12 ||
		b.DefaultWorkedDays != 11 || b.DefaultDaysWorked != 11 {
		t.Fatalf("unexpected totals: %+v", b)
	}
	if d := b.Days[24-16]; d.DayType != DaySpecialNonWorking || !d.Scheduled || d.PaidNotWorked {
		t.Fatalf("special non-working day = %+v", d)
	}
	if d := b.Days[25-16]; d.DayType != DaySpecialWorking || !d.Scheduled || d.PaidNotWorked {
		t.Fatalf("special working weekday = %+v", d)
	}
	for _, offset := range []int{26 - 16, 27 - 16} {
		d := b.Days[offset]
		if d.DayType != DayRestDay || d.Scheduled || d.HolidayID != 0 || d.HolidayName != "" || d.PaidNotWorked {
			t.Fatalf("holiday on non-scheduled day had an effect: %+v", d)
		}
	}

	paidSpecial := policy
	paidSpecial.SpecialNonWorkingPaid = true
	b2, err := BuildCalendar(calDate(2026, 12, 16), calDate(2026, 12, 31), workDays, holidays, paidSpecial)
	if err != nil {
		t.Fatal(err)
	}
	if b2.ScheduledDays != 12 || b2.PaidNotWorkedDays != 1 || b2.WorkDays != 12 ||
		b2.DefaultWorkedDays != 11 || b2.DefaultDaysWorked != 12 {
		t.Fatalf("paid special non-working totals: %+v", b2)
	}

	// One unpaid special non-working weekday alone: 11 payable out of 12 scheduled.
	only, err := BuildCalendar(calDate(2026, 12, 16), calDate(2026, 12, 31), workDays, holidays[:1], policy)
	if err != nil {
		t.Fatal(err)
	}
	if only.ScheduledDays != 12 || only.PaidNotWorkedDays != 0 || only.WorkDays != 12 ||
		only.DefaultWorkedDays != 11 || only.DefaultDaysWorked != 11 {
		t.Fatalf("unpaid special non-working totals: %+v", only)
	}
}

func TestResolveHolidayPrecedenceAndTieBreak(t *testing.T) {
	date := calDate(2026, 12, 25)
	holidays := []CalendarHoliday{
		{ID: 1, Date: date, Name: "National Regular", Kind: "regular", Scope: "national", Active: true},
		{ID: 2, Date: date, Name: "Company Special Working", Kind: "special_working", Scope: "company", Active: true},
		{ID: 3, Date: date, Name: "Regional Regular", Kind: "regular", Scope: "regional", Active: true},
		{ID: 4, Date: date, Name: "Inactive Company", Kind: "regular", Scope: "company", Active: false},
	}
	// Kind precedence is evaluated first: a regular holiday beats the
	// higher-scope company special_working; among the regulars, regional scope
	// beats national.
	got, ok := ResolveHoliday(date, holidays)
	if !ok || got.Name != "Regional Regular" {
		t.Fatalf("kind precedence = %+v, ok=%v", got, ok)
	}
	// Same kind, scope company (3) beats regional (2) and national (1).
	holidays = []CalendarHoliday{
		{ID: 1, Date: date, Name: "National Regular", Kind: "regular", Scope: "national", Active: true},
		{ID: 2, Date: date, Name: "Company Regular", Kind: "regular", Scope: "company", Active: true},
		{ID: 3, Date: date, Name: "Regional Regular", Kind: "regular", Scope: "regional", Active: true},
		{ID: 4, Date: date, Name: "Inactive Company", Kind: "regular", Scope: "company", Active: false},
	}
	got, ok = ResolveHoliday(date, holidays)
	if !ok || got.Name != "Company Regular" {
		t.Fatalf("scope precedence = %+v, ok=%v", got, ok)
	}
	// Among same-scope, same-kind holidays, lowest ID wins.
	holidays = append(holidays,
		CalendarHoliday{ID: 10, Date: date, Name: "Company Regular B", Kind: "regular", Scope: "company", Active: true},
		CalendarHoliday{ID: 5, Date: date, Name: "Company Regular A", Kind: "regular", Scope: "company", Active: true},
	)
	got, ok = ResolveHoliday(date, holidays)
	if !ok || got.ID != 2 || got.Name != "Company Regular" {
		t.Fatalf("lowest ID tie-break = %+v, ok=%v", got, ok)
	}
	// Same-scope kind precedence: regular > special_nonworking > special_working.
	holidays = []CalendarHoliday{
		{ID: 1, Date: date, Name: "Company Special Working", Kind: "special_working", Scope: "company", Active: true},
		{ID: 2, Date: date, Name: "Company Special NonWorking", Kind: "special_nonworking", Scope: "company", Active: true},
		{ID: 3, Date: date, Name: "Company Regular", Kind: "regular", Scope: "company", Active: true},
	}
	got, ok = ResolveHoliday(date, holidays)
	if !ok || got.Kind != "regular" || got.ID != 3 {
		t.Fatalf("kind precedence = %+v, ok=%v", got, ok)
	}
	if _, ok := ResolveHoliday(calDate(2026, 12, 24), holidays); ok {
		t.Fatal("expected no holiday on Dec 24")
	}
}

func TestBuildCalendarEmptyWorkDaysUsesFallback(t *testing.T) {
	b, err := BuildCalendar(calDate(2026, 12, 1), calDate(2026, 12, 15), nil, nil, DefaultCalendarPolicy())
	if err != nil {
		t.Fatal(err)
	}
	if b.ScheduledDays != 11 || b.DefaultDaysWorked != 11 || b.WorkDays != 11 {
		t.Fatalf("fallback totals: %+v", b)
	}
}

func TestBuildCalendarReversedPeriodErrors(t *testing.T) {
	if _, err := BuildCalendar(calDate(2026, 12, 31), calDate(2026, 12, 16), nil, nil, DefaultCalendarPolicy()); err == nil {
		t.Fatal("expected error for reversed period")
	}
}

func TestCalendarDefaultsPreserveMonthlyBase(t *testing.T) {
	const baseMonthly int64 = 4000000 // centavos
	rules := DefaultPHRules()
	workDays, _ := ParseWorkDays("1,2,3,4,5")
	holidays := []CalendarHoliday{
		{ID: 1, Date: calDate(2026, 12, 25), Name: "Christmas Day", Kind: "regular", Scope: "national", Active: true},
		{ID: 2, Date: calDate(2026, 12, 30), Name: "Rizal Day", Kind: "regular", Scope: "national", Active: true},
	}
	aCal, err := BuildCalendar(calDate(2026, 12, 1), calDate(2026, 12, 15), workDays, nil, DefaultCalendarPolicy())
	if err != nil {
		t.Fatal(err)
	}
	bCal, err := BuildCalendar(calDate(2026, 12, 16), calDate(2026, 12, 31), workDays, holidays, DefaultCalendarPolicy())
	if err != nil {
		t.Fatal(err)
	}
	a, b := aCal.Defaults(), bCal.Defaults()
	if a.WorkDays != 11 || a.DaysWorked != 11 || b.WorkDays != 12 || b.DaysWorked != 12 {
		t.Fatalf("unexpected A/B defaults: %+v / %+v", a, b)
	}
	payA := Compute(Input{BaseMonthly: baseMonthly, PayFrequency: "semi-monthly", WorkDays: a.WorkDays, DaysWorked: a.DaysWorked}, rules).BasicPay
	payB := Compute(Input{BaseMonthly: baseMonthly, PayFrequency: "semi-monthly", WorkDays: b.WorkDays, DaysWorked: b.DaysWorked}, rules).BasicPay
	if payA+payB != baseMonthly {
		t.Fatalf("Dec A + Dec B basic pay = %d, want %d", payA+payB, baseMonthly)
	}
	absent := Compute(Input{BaseMonthly: baseMonthly, PayFrequency: "semi-monthly", WorkDays: b.WorkDays, DaysWorked: b.DaysWorked - 1}, rules).BasicPay
	if absent >= payB || absent <= 0 {
		t.Fatalf("absent one day basic pay = %d, want between 0 and %d", absent, payB)
	}
}
