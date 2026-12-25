package web

import (
	"context"
	"encoding/csv"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"erp/internal/blob"
	"erp/internal/domain"
	"erp/internal/store"
)

func newTestServer(t *testing.T) (*Server, *store.Memory) {
	t.Helper()
	blobs, err := blob.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mem := store.NewMemory(true)
	s, err := New(mem, blobs, slog.New(slog.NewTextHandler(io.Discard, nil)), "Test", "Filesystem", []string{"dashboard", "sales", "inventory", "purchasing", "finance", "documents", "people", "attendance", "payroll_ph"}, "₱")
	if err != nil {
		t.Fatal(err)
	}
	return s, mem
}

func testServer(t *testing.T) http.Handler {
	s, _ := newTestServer(t)
	return s.Handler()
}

func get(t *testing.T, h http.Handler, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec.Code, rec.Body.String()
}

func post(t *testing.T, h http.Handler, path string, form url.Values) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestPagesRender(t *testing.T) {
	h := testServer(t)
	pages := map[string]string{
		"/":           "Revenue collected",
		"/sales":      "Customers",
		"/inventory":  "Stock on hand",
		"/purchasing": "Suppliers",
		"/finance":    "Invoices",
		"/people":     "Team directory",
	}
	for path, want := range pages {
		code, body := get(t, h, path)
		if code != http.StatusOK {
			t.Errorf("%s = %d", path, code)
		}
		if !strings.Contains(body, want) {
			t.Errorf("%s missing %q", path, want)
		}
	}
}

func TestHealth(t *testing.T) {
	h := testServer(t)
	for _, path := range []string{"/healthz", "/readyz"} {
		if code, _ := get(t, h, path); code != http.StatusOK {
			t.Errorf("%s = %d", path, code)
		}
	}
}

func TestCustomerSearchPartial(t *testing.T) {
	h := testServer(t)
	code, body := get(t, h, "/sales/customers?q=austin")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "Bluebird Foods") || strings.Contains(body, "Aurora Interiors") {
		t.Errorf("search filtered incorrectly: %s", body)
	}
}

func TestCreateCustomer(t *testing.T) {
	h := testServer(t)
	code, body := post(t, h, "/sales/customers", url.Values{"name": {"New Co"}, "city": {"Reno"}})
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "New Co") || !strings.Contains(body, "Customer added") {
		t.Errorf("response missing customer or toast")
	}
}

func TestAdjustStock(t *testing.T) {
	h := testServer(t)
	code, body := post(t, h, "/inventory/adjust", url.Values{"id": {"1"}, "delta": {"10"}})
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "Stock updated for SKU-101") {
		t.Errorf("missing success toast: %s", body)
	}
}

func TestPayrollPageRenders(t *testing.T) {
	h := testServer(t)
	code, body := get(t, h, "/payroll")
	if code != http.StatusOK {
		t.Fatalf("status=%d", code)
	}
	for _, want := range []string{"Payroll", "Maya Chen", "Compute draft run", "SSS", "PhilHealth", "Pag-IBIG", "BIR withholding"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestPayrollRunCreateAndFinalize(t *testing.T) {
	h := testServer(t)
	// create run for period 1
	code, _ := post(t, h, "/payroll/runs", url.Values{"period_id": {"1"}})
	if code != http.StatusSeeOther && code != http.StatusOK {
		t.Fatalf("create run status=%d", code)
	}
	// page should show draft run
	_, body := get(t, h, "/payroll?run=1")
	for _, want := range []string{"Run #1", "draft", "Payslips", "Net"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in run view", want)
		}
	}
	// finalize
	code, _ = post(t, h, "/payroll/runs/1/finalize", nil)
	if code != http.StatusSeeOther && code != http.StatusOK {
		t.Fatalf("finalize status=%d", code)
	}
	_, body = get(t, h, "/payroll?run=1")
	if !strings.Contains(body, "finalized") {
		t.Fatalf("expected finalized in body")
	}
}

func TestPayrollPeriodCreate(t *testing.T) {
	h := testServer(t)
	code, _ := post(t, h, "/payroll/periods", url.Values{"code": {"2027-01-A"}, "frequency": {"semi-monthly"}, "start_date": {"2027-01-01"}, "end_date": {"2027-01-15"}, "pay_date": {"2027-01-15"}})
	if code != http.StatusSeeOther && code != http.StatusOK {
		t.Fatalf("status=%d", code)
	}
	_, body := get(t, h, "/payroll")
	if !strings.Contains(body, "2027-01-A") {
		t.Fatalf("missing created period")
	}
}

func TestPayrollExportAndDeleteDraft(t *testing.T) {
	h := testServer(t)
	code, _ := post(t, h, "/payroll/runs", url.Values{"period_id": {"1"}})
	if code != http.StatusSeeOther && code != http.StatusOK {
		t.Fatalf("create status=%d", code)
	}
	code, body := get(t, h, "/payroll/runs/1/export")
	if code != http.StatusOK {
		t.Fatalf("export status=%d", code)
	}
	for _, want := range []string{"EmployeeName", "GrossCentavos", "NetPay", "BasicPayCentavos", "DaysWorked", "Maya Chen", "TOTAL"} {
		if !strings.Contains(body, want) {
			t.Fatalf("export missing %q", want)
		}
	}
	// delete draft
	code, _ = post(t, h, "/payroll/runs/1/delete", nil)
	if code != http.StatusSeeOther && code != http.StatusOK {
		t.Fatalf("delete status=%d", code)
	}
	code, body = get(t, h, "/payroll?run=1")
	if code != http.StatusOK {
		t.Fatalf("status=%d", code)
	}
	if strings.Contains(body, "Payslips -- Run #1") {
		t.Fatalf("deleted run should not be shown")
	}
	_, body = get(t, h, "/payroll")
	if strings.Contains(body, "Run #1") {
		t.Fatalf("deleted run should not be listed")
	}
}

func TestPayrollFinalizedRunCannotDelete(t *testing.T) {
	h := testServer(t)
	_, _ = post(t, h, "/payroll/runs", url.Values{"period_id": {"1"}})
	_, _ = post(t, h, "/payroll/runs/1/finalize", nil)
	code, _ := post(t, h, "/payroll/runs/1/delete", nil)
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 deleting finalized run, got %d", code)
	}
}

func TestAttendancePageAndPayrollUsesAttendance(t *testing.T) {
	h := testServer(t)
	code, body := get(t, h, "/attendance")
	if code != http.StatusOK {
		t.Fatalf("status=%d", code)
	}
	if !strings.Contains(body, "Attendance sheet") {
		t.Fatalf("missing attendance page")
	}
	// save attendance for period 1, employee 2 = 5d 4h worked out of 11d 0h
	code, _ = post(t, h, "/attendance", url.Values{"period_id": {"1"}, "employee_id": {"1", "2", "3"}, "work_days_1": {"11"}, "work_hours_1": {"0"}, "days_worked_1": {"11"}, "hours_worked_1": {"0"}, "work_days_2": {"11"}, "work_hours_2": {"0"}, "days_worked_2": {"5"}, "hours_worked_2": {"4"}, "work_days_3": {"11"}, "work_hours_3": {"0"}, "days_worked_3": {"11"}, "hours_worked_3": {"0"}})
	if code != http.StatusSeeOther && code != http.StatusOK {
		t.Fatalf("save status=%d", code)
	}
	// compute run uses attendance
	code, _ = post(t, h, "/payroll/runs", url.Values{"period_id": {"1"}})
	if code != http.StatusSeeOther && code != http.StatusOK {
		t.Fatalf("run status=%d", code)
	}
	code, body = get(t, h, "/payroll?run=1")
	if code != http.StatusOK {
		t.Fatalf("status=%d", code)
	}
	if !strings.Contains(body, "5d 4h / 11d") {
		t.Fatalf("expected prorated attendance in payslip")
	}
}

func TestPayrollDeletePeriod(t *testing.T) {
	h := testServer(t)

	// create a draft run for period 2
	code, _ := post(t, h, "/payroll/runs", url.Values{"period_id": {"2"}})
	if code != http.StatusSeeOther && code != http.StatusOK {
		t.Fatalf("create run status=%d", code)
	}
	_, body := get(t, h, "/payroll")
	if !strings.Contains(body, "In use") {
		t.Fatalf("expected In use label for period with run")
	}
	if !strings.Contains(body, `/payroll/periods/1/delete`) {
		t.Fatalf("expected delete form for unused period 1")
	}
	if strings.Contains(body, `/payroll/periods/2/delete`) {
		t.Fatalf("period with run should not show delete form")
	}

	// draft run blocks deletion
	code, body = post(t, h, "/payroll/periods/2/delete", nil)
	if code != http.StatusConflict || !strings.Contains(body, "payroll runs") {
		t.Fatalf("expected 409 with payroll runs error, got %d: %s", code, body)
	}

	// finalized run also blocks deletion
	code, _ = post(t, h, "/payroll/runs/1/finalize", nil)
	if code != http.StatusSeeOther && code != http.StatusOK {
		t.Fatalf("finalize status=%d", code)
	}
	code, body = post(t, h, "/payroll/periods/2/delete", nil)
	if code != http.StatusConflict || !strings.Contains(body, "payroll runs") {
		t.Fatalf("expected 409 with payroll runs error, got %d: %s", code, body)
	}

	// malformed id and nonexistent period
	code, _ = post(t, h, "/payroll/periods/abc/delete", nil)
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 for malformed period id, got %d", code)
	}
	code, _ = post(t, h, "/payroll/periods/999/delete", nil)
	if code != http.StatusNotFound {
		t.Fatalf("expected 404 for nonexistent period, got %d", code)
	}

	// create a fresh period, delete its draft run, then delete the period
	code, _ = post(t, h, "/payroll/periods", url.Values{"code": {"2027-02-ZZ"}, "frequency": {"semi-monthly"}, "start_date": {"2027-01-01"}, "end_date": {"2027-01-15"}, "pay_date": {"2027-01-15"}})
	if code != http.StatusSeeOther && code != http.StatusOK {
		t.Fatalf("create period status=%d", code)
	}
	code, _ = post(t, h, "/payroll/runs", url.Values{"period_id": {"3"}})
	if code != http.StatusSeeOther && code != http.StatusOK {
		t.Fatalf("create draft run status=%d", code)
	}
	code, _ = post(t, h, "/payroll/periods/3/delete", nil)
	if code != http.StatusConflict {
		t.Fatalf("expected 409 deleting period with draft run, got %d", code)
	}
	code, _ = post(t, h, "/payroll/runs/2/delete", nil)
	if code != http.StatusSeeOther && code != http.StatusOK {
		t.Fatalf("delete draft run status=%d", code)
	}
	code, _ = post(t, h, "/payroll/periods/3/delete", nil)
	if code != http.StatusSeeOther {
		t.Fatalf("expected 303 deleting unused period, got %d", code)
	}
	_, body = get(t, h, "/payroll")
	if strings.Contains(body, "2027-02-ZZ") || strings.Contains(body, `/payroll/periods/3/delete`) {
		t.Fatalf("deleted period still shown")
	}
}

func validAttendanceForm() url.Values {
	return url.Values{
		"period_id":      {"1"},
		"employee_id":    {"1", "2"},
		"work_days_1":    {"11"},
		"work_hours_1":   {"0"},
		"days_worked_1":  {"11"},
		"hours_worked_1": {"0"},
		"work_days_2":    {"11"},
		"work_hours_2":   {"0"},
		"days_worked_2":  {"5"},
		"hours_worked_2": {"3"},
	}
}

func TestSaveAttendanceRejectsInvalidInput(t *testing.T) {
	s, mem := newTestServer(t)
	h := s.Handler()
	cases := []struct {
		name   string
		mutate func(url.Values)
	}{
		{"NaN", func(f url.Values) { f.Set("days_worked_2", "NaN") }},
		{"Inf", func(f url.Values) { f.Set("hours_worked_2", "+Inf") }},
		{"fractional hours", func(f url.Values) { f.Set("hours_worked_2", "4.9") }},
		{"hours 8", func(f url.Values) { f.Set("hours_worked_2", "8") }},
		{"scheduled hours 8", func(f url.Values) { f.Set("work_hours_2", "8") }},
		{"worked exceeds scheduled", func(f url.Values) { f.Set("days_worked_2", "12") }},
		{"worked exceeds scheduled by hours", func(f url.Values) {
			f.Set("days_worked_2", "11")
			f.Set("hours_worked_2", "1")
		}},
		{"zero scheduled", func(f url.Values) {
			f.Set("work_days_2", "0")
			f.Set("work_hours_2", "0")
			f.Set("days_worked_2", "0")
			f.Set("hours_worked_2", "0")
		}},
		{"garbage text", func(f url.Values) { f.Set("work_days_2", "abc") }},
		{"fractional days", func(f url.Values) { f.Set("work_days_2", "11.5") }},
		{"days over 366", func(f url.Values) { f.Set("work_days_2", "367") }},
		{"scheduled days+hours over 366", func(f url.Values) {
			f.Set("work_days_2", "366")
			f.Set("work_hours_2", "7")
			f.Set("days_worked_2", "366")
			f.Set("hours_worked_2", "7")
		}},
		{"negative days", func(f url.Values) { f.Set("days_worked_2", "-1") }},
		{"malformed employee id", func(f url.Values) { f.Set("employee_id", "bad") }},
		{"malformed period id", func(f url.Values) { f.Set("period_id", "bad") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			form := validAttendanceForm()
			tc.mutate(form)
			code, _ := post(t, h, "/attendance", form)
			if code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", code)
			}
			rows, err := mem.ListAttendance(context.Background(), 1)
			if err != nil {
				t.Fatal(err)
			}
			for _, a := range rows {
				if a.ID != 0 {
					t.Fatalf("invalid input wrote attendance row: %+v", a)
				}
			}
		})
	}
}

func TestAttendanceFractionalDayPrecisionExportAndDisplay(t *testing.T) {
	s, _ := newTestServer(t)
	h := s.Handler()
	// employee 2: 5d 3h worked = 5.375 days out of 11d
	form := validAttendanceForm()
	code, _ := post(t, h, "/attendance", form)
	if code != http.StatusSeeOther && code != http.StatusOK {
		t.Fatalf("save attendance status=%d", code)
	}
	code, _ = post(t, h, "/payroll/runs", url.Values{"period_id": {"1"}})
	if code != http.StatusSeeOther && code != http.StatusOK {
		t.Fatalf("create run status=%d", code)
	}
	_, body := get(t, h, "/payroll?run=1")
	if !strings.Contains(body, "5d 3h / 11d") {
		t.Fatalf("payslip page missing 5d 3h / 11d")
	}
	code, body = get(t, h, "/payroll/runs/1/export")
	if code != http.StatusOK {
		t.Fatalf("export status=%d", code)
	}
	rows, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	if len(rows) < 5 { // header + 3 employees + TOTAL
		t.Fatalf("unexpected CSV row count %d: %s", len(rows), body)
	}
	header := rows[0]
	cols := make(map[string]int, len(header))
	for i, name := range header {
		cols[name] = i
	}
	for _, name := range []string{"EmployeeCode", "DaysWorked", "WorkDays", "GrossCentavos"} {
		if _, ok := cols[name]; !ok {
			t.Fatalf("CSV header missing %q: %v", name, header)
		}
	}
	found := false
	for _, row := range rows[1:] {
		if len(row) != len(header) {
			t.Fatalf("CSV row has %d columns, want %d: %v", len(row), len(header), row)
		}
		if row[cols["EmployeeCode"]] != "E-1002" {
			continue
		}
		found = true
		if got := row[cols["DaysWorked"]]; got != "5.375" {
			t.Errorf("DaysWorked = %q, want 5.375", got)
		}
		if got := row[cols["WorkDays"]]; got != "11.000" {
			t.Errorf("WorkDays = %q, want 11.000", got)
		}
		gross, err := strconv.ParseInt(row[cols["GrossCentavos"]], 10, 64)
		if err != nil || gross <= 0 {
			t.Errorf("GrossCentavos = %q, want positive integer: %v", row[cols["GrossCentavos"]], err)
		}
	}
	if !found {
		t.Fatalf("CSV export missing employee E-1002: %s", body)
	}
}

func TestSaveAttendanceRejectsEmptyUnknownAndMissingPeriod(t *testing.T) {
	s, mem := newTestServer(t)
	h := s.Handler()

	assertNoRows := func(t *testing.T) {
		t.Helper()
		rows, err := mem.ListAttendance(context.Background(), 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range rows {
			if a.ID != 0 {
				t.Fatalf("rejected form wrote attendance row: %+v", a)
			}
		}
	}

	t.Run("no employees submitted", func(t *testing.T) {
		code, body := post(t, h, "/attendance", url.Values{"period_id": {"1"}})
		if code != http.StatusBadRequest || !strings.Contains(body, "no employees submitted") {
			t.Fatalf("status = %d, want 400 with no employees submitted: %s", code, body)
		}
		assertNoRows(t)
	})

	t.Run("unknown employee alongside valid employee", func(t *testing.T) {
		form := validAttendanceForm()
		form.Add("employee_id", "999")
		form.Set("work_days_999", "11")
		form.Set("work_hours_999", "0")
		form.Set("days_worked_999", "11")
		form.Set("hours_worked_999", "0")
		code, body := post(t, h, "/attendance", form)
		if code != http.StatusBadRequest || !strings.Contains(body, "999") {
			t.Fatalf("status = %d, want 400 mentioning employee 999: %s", code, body)
		}
		assertNoRows(t)
	})

	t.Run("missing period", func(t *testing.T) {
		form := validAttendanceForm()
		form.Set("period_id", "999")
		code, body := post(t, h, "/attendance", form)
		if code != http.StatusNotFound || !strings.Contains(body, "999") {
			t.Fatalf("status = %d, want 404 mentioning period 999: %s", code, body)
		}
		assertNoRows(t)
	})
}

func TestAttendanceCalendarBreakdownAndPinReset(t *testing.T) {
	s, mem := newTestServer(t)
	h := s.Handler()
	ctx := context.Background()

	code, body := get(t, h, "/attendance?period=2")
	if code != http.StatusOK {
		t.Fatalf("status=%d", code)
	}
	for _, want := range []string{
		"Organization default schedule: Mon-Fri, 8h/day.",
		"Default scheduled 12d, paid holiday 2d (payable 12d)",
		"Christmas Day", "Rizal Day", "Paid holiday", "Calendar default",
		"scheduled_days_1", "paid_not_worked_days_1", "worked_days_1",
		"12d / 12d",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("Dec B breakdown missing %q", want)
		}
	}

	// Canonical form fields pin a manual snapshot (absent one scheduled day).
	form := url.Values{
		"period_id":               {"2"},
		"employee_id":             {"1"},
		"scheduled_days_1":        {"12"},
		"scheduled_hours_1":       {"0"},
		"paid_not_worked_days_1":  {"2"},
		"paid_not_worked_hours_1": {"0"},
		"worked_days_1":           {"9"},
		"worked_hours_1":          {"0"},
	}
	code, _ = post(t, h, "/attendance", form)
	if code != http.StatusSeeOther {
		t.Fatalf("save status=%d", code)
	}
	rows, err := mem.ListAttendance(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range rows {
		if a.EmployeeID != 1 {
			continue
		}
		if !a.Pinned || a.Source != store.AttendanceSourceManual ||
			a.ScheduledDays != 12 || a.PaidNotWorkedDays != 2 || a.WorkedDays != 9 ||
			a.WorkDays != 12 || a.DaysWorked != 11 {
			t.Fatalf("expected pinned manual snapshot, got %+v", a)
		}
	}
	_, body = get(t, h, "/attendance?period=2")
	if !strings.Contains(body, "Pinned") || !strings.Contains(body, "reset_employee_id") || !strings.Contains(body, "11d / 12d") {
		t.Fatalf("pinned badge, reset action, or payable days missing")
	}

	// Reset unpins and restores the calendar defaults.
	code, _ = post(t, h, "/attendance/reset", url.Values{"period_id": {"2"}, "reset_employee_id": {"1"}})
	if code != http.StatusSeeOther {
		t.Fatalf("reset status=%d", code)
	}
	rows, err = mem.ListAttendance(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range rows {
		if a.EmployeeID != 1 {
			continue
		}
		if a.Pinned || a.Source != store.AttendanceSourceCalendar ||
			a.ScheduledDays != 12 || a.PaidNotWorkedDays != 2 || a.WorkedDays != 10 ||
			a.WorkDays != 12 || a.DaysWorked != 12 {
			t.Fatalf("expected unpinned calendar defaults, got %+v", a)
		}
	}
}

func TestCalendarPageAndCRUD(t *testing.T) {
	s, mem := newTestServer(t)
	h := s.Handler()
	ctx := context.Background()

	code, body := get(t, h, "/calendar")
	if code != http.StatusOK {
		t.Fatalf("status=%d", code)
	}
	for _, want := range []string{"Holidays", "Work schedules", "Standard (Mon-Fri)", "Christmas Day", "Rizal Day", "Employee schedule assignments"} {
		if !strings.Contains(body, want) {
			t.Errorf("calendar page missing %q", want)
		}
	}

	// Create a holiday.
	code, _ = post(t, h, "/calendar/holidays", url.Values{
		"holiday_date": {"2026-12-24"}, "name": {"Special Day"},
		"kind": {"special_nonworking"}, "scope": {"company"}, "active": {"on"},
	})
	if code != http.StatusSeeOther {
		t.Fatalf("create holiday status=%d", code)
	}
	holidays, err := mem.ListHolidays(ctx, 1)
	if err != nil || len(holidays) != 3 {
		t.Fatalf("holidays = %+v, err=%v", holidays, err)
	}
	var created domain.Holiday
	for _, hd := range holidays {
		if hd.Name == "Special Day" {
			created = hd
		}
	}
	if created.Kind != domain.HolidayKindSpecialNonWorking || created.Scope != domain.HolidayScopeCompany || !created.Active {
		t.Fatalf("unexpected created holiday: %+v", created)
	}
	// A scheduled unpaid special non-working day reduces payable days by 1 (11/12).
	rows, err := mem.ListAttendance(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range rows {
		if a.ScheduledDays != 12 || a.PaidNotWorkedDays != 2 || a.WorkedDays != 9 ||
			a.WorkDays != 12 || a.DaysWorked != 11 {
			t.Fatalf("unexpected defaults after special non-working holiday: %+v", a)
		}
	}

	// Invalid holiday form  to  400; unknown holiday delete  to  404.
	code, _ = post(t, h, "/calendar/holidays", url.Values{"holiday_date": {"bad"}, "name": {"Bad"}})
	if code != http.StatusBadRequest {
		t.Fatalf("invalid holiday status=%d", code)
	}
	code, _ = post(t, h, "/calendar/holidays/9999/delete", nil)
	if code != http.StatusNotFound {
		t.Fatalf("missing holiday delete status=%d", code)
	}
	code, _ = post(t, h, "/calendar/holidays/"+strconv.FormatInt(created.ID, 10)+"/delete", nil)
	if code != http.StatusSeeOther {
		t.Fatalf("delete holiday status=%d", code)
	}

	// Create and assign a weekend-only schedule for employee 1.
	code, _ = post(t, h, "/calendar/schedules", url.Values{
		"name": {"Weekend"}, "work_days": {"6,7"}, "hours_per_day": {"6"}, "active": {"on"},
	})
	if code != http.StatusSeeOther {
		t.Fatalf("create schedule status=%d", code)
	}
	schedules, err := mem.ListWorkSchedules(ctx, 1)
	if err != nil || len(schedules) != 2 {
		t.Fatalf("schedules = %+v, err=%v", schedules, err)
	}
	var weekend domain.WorkSchedule
	for _, sc := range schedules {
		if sc.Name == "Weekend" {
			weekend = sc
		}
	}
	code, _ = post(t, h, "/calendar/employees/1/schedule", url.Values{"work_schedule_id": {strconv.FormatInt(weekend.ID, 10)}})
	if code != http.StatusSeeOther {
		t.Fatalf("assign schedule status=%d", code)
	}
	rows, err = mem.ListAttendance(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range rows {
		if a.EmployeeID != 1 {
			continue
		}
		// Weekend-only schedule: 4 weekend days scheduled; Dec 25/30 regular
		// holidays fall on rest days, so they are neither scheduled nor paid.
		if a.ScheduledDays != 4 || a.PaidNotWorkedDays != 0 || a.WorkDays != 4 {
			t.Fatalf("employee schedule assignment did not change defaults: %+v", a)
		}
	}
	// Assigned schedule cannot be deleted  to  409.
	code, _ = post(t, h, "/calendar/schedules/"+strconv.FormatInt(weekend.ID, 10)+"/delete", nil)
	if code != http.StatusConflict {
		t.Fatalf("expected 409 deleting assigned schedule, got %d", code)
	}
	// Clearing the assignment permits deletion.
	code, _ = post(t, h, "/calendar/employees/1/schedule", url.Values{"work_schedule_id": {"0"}})
	if code != http.StatusSeeOther {
		t.Fatalf("clear schedule status=%d", code)
	}
	code, _ = post(t, h, "/calendar/schedules/"+strconv.FormatInt(weekend.ID, 10)+"/delete", nil)
	if code != http.StatusSeeOther {
		t.Fatalf("delete unassigned schedule status=%d", code)
	}
	code, _ = post(t, h, "/calendar/schedules", url.Values{"name": {"Bad"}, "work_days": {"9"}, "hours_per_day": {"8"}})
	if code != http.StatusBadRequest {
		t.Fatalf("invalid schedule status=%d", code)
	}
	code, _ = post(t, h, "/calendar/employees/999/schedule", url.Values{"work_schedule_id": {"0"}})
	if code != http.StatusNotFound {
		t.Fatalf("unknown employee assignment status=%d", code)
	}
}

func TestHRISNavigationAndPlainLabels(t *testing.T) {
	s, mem := newTestServer(t)
	h := s.Handler()
	ctx := context.Background()

	code, body := get(t, h, "/calendar")
	if code != http.StatusOK {
		t.Fatalf("status=%d", code)
	}
	for _, want := range []string{
		`class="nav-group">HRIS`, "Holidays &amp; schedules", "Working days",
		`name="work_days" value="1" checked`, "How defaults work",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("calendar page missing %q", want)
		}
	}
	if strings.Contains(body, "ISO weekday") || strings.Contains(body, "1,2,3,4,5") {
		t.Errorf("calendar page should not expose ISO weekday numbers as labels")
	}
	// Checkbox day selection (Mon, Tue, Wed) persists as ISO CSV and renders as day names.
	code, _ = post(t, h, "/calendar/schedules", url.Values{
		"name": {"Midweek"}, "work_days": {"1", "2", "3"}, "hours_per_day": {"8"}, "active": {"on"},
	})
	if code != http.StatusSeeOther {
		t.Fatalf("create schedule status=%d", code)
	}
	schedules, err := mem.ListWorkSchedules(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, sc := range schedules {
		if sc.Name == "Midweek" {
			found = true
			if sc.WorkDays != "1,2,3" {
				t.Fatalf("expected ISO CSV 1,2,3, got %q", sc.WorkDays)
			}
		}
	}
	if !found {
		t.Fatal("Midweek schedule not created")
	}
	_, body = get(t, h, "/calendar")
	if !strings.Contains(body, "Mon, Tue, Wed") {
		t.Errorf("calendar page should render human weekday names")
	}

	_, body = get(t, h, "/attendance?period=2")
	for _, want := range []string{"Scheduled days", "Paid holiday", "Days worked", "Unpaid days", "Paid / scheduled"} {
		if !strings.Contains(body, want) {
			t.Errorf("attendance page missing label %q", want)
		}
	}
	if strings.Contains(body, "paid not worked") || strings.Contains(body, "Paid, not worked") {
		t.Errorf("attendance page still shows confusing paid-not-worked wording")
	}
}

func TestModuleGatingPayroll(t *testing.T) {
	blobs, err := blob.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(store.NewMemory(true), blobs, slog.New(slog.NewTextHandler(io.Discard, nil)), "Test", "Filesystem", []string{"dashboard", "sales", "people"}, "₱")
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	code, body := get(t, h, "/")
	if code != http.StatusOK {
		t.Fatalf("status=%d", code)
	}
	if strings.Contains(body, "Payroll (PH)") {
		t.Fatalf("payroll nav should be hidden when module disabled")
	}
	code, _ = get(t, h, "/payroll")
	if code != http.StatusNotFound {
		t.Fatalf("expected 404 when payroll module disabled, got %d", code)
	}
	if strings.Contains(body, "Calendar") || strings.Contains(body, "Attendance") {
		t.Fatalf("attendance nav should be hidden when module disabled")
	}
	for _, path := range []string{"/attendance", "/calendar"} {
		code, _ = get(t, h, path)
		if code != http.StatusNotFound {
			t.Fatalf("expected 404 for %s when attendance module disabled, got %d", path, code)
		}
	}
}

func assertNoNestedForms(t *testing.T, body string) {
	t.Helper()
	lower := strings.ToLower(body)
	depth := 0
	for pos := 0; pos < len(lower); {
		open := strings.Index(lower[pos:], "<form")
		close := strings.Index(lower[pos:], "</form>")
		if open < 0 && close < 0 {
			break
		}
		if close >= 0 && (open < 0 || close < open) {
			depth--
			if depth < 0 {
				t.Fatal("unmatched </form>")
			}
			pos += close + len("</form>")
			continue
		}
		depth++
		if depth > 1 {
			t.Fatal("rendered attendance page contains nested <form> elements")
		}
		pos += open + len("<form")
	}
	if depth != 0 {
		t.Fatalf("unclosed <form> tags: depth=%d", depth)
	}
}

func TestAttendanceNoNestedFormsAndResetUnpinsSingleEmployee(t *testing.T) {
	s, mem := newTestServer(t)
	h := s.Handler()
	ctx := context.Background()

	// Pin two employees with custom counts.
	form := url.Values{
		"period_id":               {"2"},
		"employee_id":             {"1", "2"},
		"scheduled_days_1":        {"12"},
		"scheduled_hours_1":       {"0"},
		"paid_not_worked_days_1":  {"2"},
		"paid_not_worked_hours_1": {"0"},
		"worked_days_1":           {"9"},
		"worked_hours_1":          {"0"},
		"scheduled_days_2":        {"12"},
		"scheduled_hours_2":       {"0"},
		"paid_not_worked_days_2":  {"2"},
		"paid_not_worked_hours_2": {"0"},
		"worked_days_2":           {"8"},
		"worked_hours_2":          {"0"},
	}
	code, _ := post(t, h, "/attendance", form)
	if code != http.StatusSeeOther {
		t.Fatalf("save status=%d", code)
	}
	code, body := get(t, h, "/attendance?period=2")
	if code != http.StatusOK {
		t.Fatalf("get status=%d", code)
	}
	assertNoNestedForms(t, body)
	if !strings.Contains(body, `name="reset_employee_id"`) || !strings.Contains(body, `formaction="/attendance/reset"`) {
		t.Fatal("missing formaction reset button")
	}

	// Reset employee 1 only via reset_employee_id.
	code, _ = post(t, h, "/attendance/reset", url.Values{"period_id": {"2"}, "reset_employee_id": {"1"}})
	if code != http.StatusSeeOther {
		t.Fatalf("reset status=%d", code)
	}
	rows, err := mem.ListAttendance(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range rows {
		switch a.EmployeeID {
		case 1:
			if a.Pinned || a.Source != store.AttendanceSourceCalendar || a.WorkDays != 12 || a.DaysWorked != 12 {
				t.Fatalf("employee 1 not unpinned to calendar defaults: %+v", a)
			}
		case 2:
			if !a.Pinned || a.Source != store.AttendanceSourceManual || a.DaysWorked != 10 {
				t.Fatalf("employee 2 was modified by reset of employee 1: %+v", a)
			}
		}
	}
	// Legacy employee_id fallback still unpins only that employee.
	code, _ = post(t, h, "/attendance/reset", url.Values{"period_id": {"2"}, "employee_id": {"2"}})
	if code != http.StatusSeeOther {
		t.Fatalf("reset fallback status=%d", code)
	}
	rows, err = mem.ListAttendance(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range rows {
		if a.Pinned {
			t.Fatalf("employee %d still pinned after fallback reset: %+v", a.EmployeeID, a)
		}
	}
}

func TestGetAttendanceStatusMapping(t *testing.T) {
	h := testServer(t)
	code, _ := get(t, h, "/attendance?period=999")
	if code != http.StatusNotFound {
		t.Fatalf("unknown period status = %d, want 404", code)
	}
	code, _ = get(t, h, "/attendance?period=abc")
	if code != http.StatusBadRequest {
		t.Fatalf("malformed period status = %d, want 400", code)
	}
}

func TestAttendanceSummaryUsesOrgDefaultSchedule(t *testing.T) {
	s, _ := newTestServer(t)
	h := s.Handler()
	code, _ := post(t, h, "/calendar/schedules", url.Values{
		"name": {"Weekend"}, "work_days": {"6,7"}, "hours_per_day": {"8"},
		"active": {"on"}, "is_default": {"on"},
	})
	if code != http.StatusSeeOther {
		t.Fatalf("create default schedule status=%d", code)
	}
	code, body := get(t, h, "/attendance?period=2")
	if code != http.StatusOK {
		t.Fatalf("get status=%d", code)
	}
	for _, want := range []string{
		"Organization default schedule: Sat, Sun, 8h/day.",
		"Default scheduled 4d, paid holiday 0d (payable 4d)",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("summary missing %q", want)
		}
	}
	// Employee 1 has explicit Mon-Fri schedule (12d / 12d), labeled distinctly.
	if !strings.Contains(body, "Mon-Fri, 8h/day") || !strings.Contains(body, "12d / 12d") {
		t.Error("expected employee-specific Mon-Fri schedule badge and 12d / 12d row")
	}
}
