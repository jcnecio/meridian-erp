package web

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"erp/internal/domain"
	"erp/internal/payroll"
	"erp/internal/store"
)

// weekdayNames renders a compact human-readable weekly schedule (e.g. "Mon-Fri",
// "Mon, Wed, Fri") instead of exposing ISO weekday numbers to users.
func weekdayNames(days []time.Weekday) string {
	names := make([]string, 0, len(days))
	for _, d := range days {
		switch d {
		case time.Monday:
			names = append(names, "Mon")
		case time.Tuesday:
			names = append(names, "Tue")
		case time.Wednesday:
			names = append(names, "Wed")
		case time.Thursday:
			names = append(names, "Thu")
		case time.Friday:
			names = append(names, "Fri")
		case time.Saturday:
			names = append(names, "Sat")
		case time.Sunday:
			names = append(names, "Sun")
		}
	}
	if len(names) == 0 {
		return "No scheduled days"
	}
	if payroll.FormatWorkDays(days) == "1,2,3,4,5" {
		return "Mon-Fri"
	}
	if payroll.FormatWorkDays(days) == "1,2,3,4,5,6" {
		return "Mon-Sat"
	}
	return strings.Join(names, ", ")
}

// scheduleLabel renders a compact human-readable weekly schedule.
func scheduleLabel(days []time.Weekday, hoursPerDay float64) string {
	hStr := strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", hoursPerDay), "0"), ".")
	return fmt.Sprintf("%s, %sh/day", weekdayNames(days), hStr)
}

// orgDefaultSchedule resolves the org default active schedule (is_default,
// then first active schedule), falling back to the policy work week.
func orgDefaultSchedule(schedules []domain.WorkSchedule, policy payroll.CalendarPolicy) ([]time.Weekday, float64, bool) {
	for _, sc := range schedules {
		if sc.Active && sc.IsDefault {
			if parsed, err := payroll.ParseWorkDays(sc.WorkDays); err == nil {
				return parsed, sc.HoursPerDay, true
			}
		}
	}
	for _, sc := range schedules {
		if sc.Active {
			if parsed, err := payroll.ParseWorkDays(sc.WorkDays); err == nil {
				return parsed, sc.HoursPerDay, false
			}
		}
	}
	return policy.FallbackWorkDays, 8, false
}

// effectiveSchedule resolves an employee's active schedule, then the org default.
func effectiveSchedule(schedules []domain.WorkSchedule, scheduleID int64, policy payroll.CalendarPolicy) ([]time.Weekday, float64) {
	for _, sc := range schedules {
		if sc.ID == scheduleID && sc.Active {
			if parsed, err := payroll.ParseWorkDays(sc.WorkDays); err == nil {
				return parsed, sc.HoursPerDay
			}
		}
	}
	days, hours, _ := orgDefaultSchedule(schedules, policy)
	return days, hours
}

// calStatusLabel maps a calendar day to plain-language holiday status text.
func calStatusLabel(day payroll.CalendarDay) string {
	switch string(day.DayType) {
	case string(payroll.DayRegularHoliday):
		if day.PaidNotWorked {
			return "Paid holiday"
		}
		return "Unpaid holiday"
	case string(payroll.DaySpecialNonWorking):
		if day.PaidNotWorked {
			return "Paid holiday"
		}
		return "Unpaid holiday"
	case string(payroll.DaySpecialWorking):
		return "Special working"
	default:
		return ""
	}
}

// buildAttendanceCalendar builds full-month Mon-Sun grids for every month
// touched by [start, end]. Only days inside that range are flagged InPeriod;
// the remaining days show the same org-default schedule and holiday shading
// but are rendered muted so the selected pay period stands out.
func buildAttendanceCalendar(start, end time.Time, workDays []time.Weekday,
	holidays []payroll.CalendarHoliday, policy payroll.CalendarPolicy) ([]CalMonth, error) {
	start = time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
	end = time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, time.UTC)
	if end.Before(start) {
		return nil, fmt.Errorf("invalid calendar period: end %s precedes start %s",
			end.Format("2006-01-02"), start.Format("2006-01-02"))
	}
	var months []CalMonth
	for monthStart := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC); !monthStart.After(end); monthStart = monthStart.AddDate(0, 1, 0) {
		monthEnd := monthStart.AddDate(0, 1, -1)
		monthCal, err := payroll.BuildCalendar(monthStart, monthEnd, workDays, holidays, policy)
		if err != nil {
			return nil, err
		}
		m := CalMonth{Label: monthStart.Format("January 2006")}
		var week []CalCell
		// Leading pad cells so the first day lands on its weekday column (Mon=0).
		offset := int(monthStart.Weekday())
		if offset == 0 {
			offset = 6
		} else {
			offset--
		}
		for i := 0; i < offset; i++ {
			week = append(week, CalCell{Pad: true})
		}
		for _, day := range monthCal.Days {
			week = append(week, CalCell{
				Date:          day.Date,
				Day:           day.Date.Day(),
				Weekday:       day.Weekday.String()[:3],
				DayType:       string(day.DayType),
				HolidayName:   day.HolidayName,
				Status:        calStatusLabel(day),
				Scheduled:     day.Scheduled,
				PaidNotWorked: day.PaidNotWorked,
				InPeriod:      !day.Date.Before(start) && !day.Date.After(end),
			})
			if len(week) == 7 {
				m.Weeks = append(m.Weeks, week)
				week = nil
			}
		}
		if len(week) > 0 {
			for len(week) < 7 {
				week = append(week, CalCell{Pad: true})
			}
			m.Weeks = append(m.Weeks, week)
		}
		months = append(months, m)
	}
	return months, nil
}

func (s *Server) attendance(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	periods, err := s.store.ListPayPeriods(ctx)
	if err != nil {
		s.fail(w, err)
		return
	}
	var periodID int64
	if v := r.URL.Query().Get("period"); v != "" {
		parsed, err := strconv.ParseInt(v, 10, 64)
		if err != nil || parsed <= 0 {
			http.Error(w, "invalid period", http.StatusBadRequest)
			return
		}
		periodID = parsed
	} else if len(periods) > 0 {
		periodID = periods[0].ID
	}
	var rows []domain.AttendanceRecord
	var breakdown *payroll.CalendarBreakdown
	var schedLabel string
	var calMonths []CalMonth
	var periodLabel string
	empSchedules := map[int64]string{}
	if periodID != 0 {
		rows, err = s.store.ListAttendance(ctx, periodID)
		if err != nil {
			switch {
			case errors.Is(err, store.ErrPayPeriodNotFound):
				http.Error(w, fmt.Sprintf("pay period %d not found", periodID), http.StatusNotFound)
			default:
				s.fail(w, err)
			}
			return
		}
		var selected domain.PayPeriod
		for _, p := range periods {
			if p.ID == periodID {
				selected = p
				break
			}
		}
		if selected.ID != 0 {
			policy := payroll.DefaultCalendarPolicy()
			schedules, listErr := s.store.ListWorkSchedules(ctx, 1)
			if listErr != nil {
				s.fail(w, listErr)
				return
			}
			workDays, hoursPerDay, explicitDefault := orgDefaultSchedule(schedules, policy)
			label := "Fallback schedule: " + scheduleLabel(workDays, hoursPerDay) + "."
			if explicitDefault {
				label = "Organization default schedule: " + scheduleLabel(workDays, hoursPerDay) + "."
			}
			schedLabel = label
			emps, listErr := s.store.ListEmployeesPH(ctx)
			if listErr != nil {
				s.fail(w, listErr)
				return
			}
			for _, e := range emps {
				dw, dh := effectiveSchedule(schedules, e.WorkScheduleID, policy)
				empSchedules[e.ID] = scheduleLabel(dw, dh)
			}
			holidays, listErr := s.store.ListHolidays(ctx, 1)
			if listErr != nil {
				s.fail(w, listErr)
				return
			}
			calHolidays := make([]payroll.CalendarHoliday, 0, len(holidays))
			for _, h := range holidays {
				calHolidays = append(calHolidays, payroll.CalendarHoliday{
					ID: h.ID, Date: h.Date, Name: h.Name, Kind: h.Kind, Scope: h.Scope, Active: h.Active,
				})
			}
			computed, calErr := payroll.BuildCalendar(selected.StartDate, selected.EndDate, workDays, calHolidays, policy)
			if calErr != nil {
				s.fail(w, calErr)
				return
			}
			breakdown = &computed
			calMonths, calErr = buildAttendanceCalendar(selected.StartDate, selected.EndDate, workDays, calHolidays, policy)
			if calErr != nil {
				s.fail(w, calErr)
				return
			}
			periodLabel = fmt.Sprintf("%s - %s", selected.StartDate.Format("2 Jan 2006"), selected.EndDate.Format("2 Jan 2006"))
			if selected.Code != "" {
				periodLabel = selected.Code + " (" + periodLabel + ")"
			}
		}
	}
	s.tmpl.render(w, "attendance", viewData{
		Title: "Attendance", Active: "attendance", Backend: s.backend, EnabledModules: s.modules,
		PayPeriods: periods, Attendance: rows, SelectedPeriodID: periodID,
		AttendanceBreakdown: breakdown, AttendanceSchedule: schedLabel,
		AttendanceSchedules:   empSchedules,
		AttendanceCalendar:    calMonths,
		AttendancePeriodLabel: periodLabel,
		AttendanceSaved:       r.URL.Query().Get("saved") == "1",
	})
}

// parseWholeField parses a whole-number form field in [min, max], rejecting
// parse errors, NaN/Inf and fractional values instead of coercing them.
func parseWholeField(raw string, min, max float64) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) || v < min || v > max {
		return 0, false
	}
	return v, true
}

// formValueWithAlias returns the canonical form field when present, otherwise
// the legacy alias, otherwise "".
func formValueWithAlias(form map[string][]string, canonical, legacy string) string {
	if vals, ok := form[canonical]; ok && len(vals) > 0 {
		return vals[0]
	}
	if vals, ok := form[legacy]; ok && len(vals) > 0 {
		return vals[0]
	}
	return ""
}

func (s *Server) saveAttendance(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	periodID, err := strconv.ParseInt(r.FormValue("period_id"), 10, 64)
	if err != nil || periodID <= 0 {
		http.Error(w, "invalid period", http.StatusBadRequest)
		return
	}
	employeeIDs := r.Form["employee_id"]
	if len(employeeIDs) == 0 {
		http.Error(w, "no employees submitted", http.StatusBadRequest)
		return
	}
	periods, err := s.store.ListPayPeriods(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	periodExists := false
	for _, p := range periods {
		if p.ID == periodID {
			periodExists = true
			break
		}
	}
	if !periodExists {
		http.Error(w, fmt.Sprintf("pay period %d not found", periodID), http.StatusNotFound)
		return
	}
	emps, err := s.store.ListEmployeesPH(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	activeEmployees := make(map[int64]bool, len(emps))
	for _, e := range emps {
		if e.Status == "active" {
			activeEmployees[e.ID] = true
		}
	}
	for _, idStr := range employeeIDs {
		empID, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil || empID <= 0 {
			http.Error(w, "invalid employee", http.StatusBadRequest)
			return
		}
		if !activeEmployees[empID] {
			http.Error(w, fmt.Sprintf("employee %d not found or inactive", empID), http.StatusBadRequest)
			return
		}
	}
	// Validate every submitted row before writing anything so a bad row cannot
	// leave a partially saved attendance sheet.
	records := make([]domain.AttendanceRecord, 0, len(employeeIDs))
	for _, idStr := range employeeIDs {
		empID, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil || empID <= 0 {
			http.Error(w, "invalid employee", http.StatusBadRequest)
			return
		}
		schedD, ok := parseWholeField(formValueWithAlias(r.Form, "scheduled_days_"+idStr, "work_days_"+idStr), 0, 366)
		if !ok {
			http.Error(w, "invalid scheduled days", http.StatusBadRequest)
			return
		}
		schedH, ok := parseWholeField(formValueWithAlias(r.Form, "scheduled_hours_"+idStr, "work_hours_"+idStr), 0, 7)
		if !ok {
			http.Error(w, "invalid scheduled hours", http.StatusBadRequest)
			return
		}
		paidDRaw := r.FormValue("paid_not_worked_days_" + idStr)
		paidHRaw := r.FormValue("paid_not_worked_hours_" + idStr)
		paidD, ok := 0.0, true
		if strings.TrimSpace(paidDRaw) != "" {
			paidD, ok = parseWholeField(paidDRaw, 0, 366)
			if !ok {
				http.Error(w, "invalid paid not worked days", http.StatusBadRequest)
				return
			}
		}
		paidH, ok := 0.0, true
		if strings.TrimSpace(paidHRaw) != "" {
			paidH, ok = parseWholeField(paidHRaw, 0, 7)
			if !ok {
				http.Error(w, "invalid paid not worked hours", http.StatusBadRequest)
				return
			}
		}
		workedD, ok := parseWholeField(formValueWithAlias(r.Form, "worked_days_"+idStr, "days_worked_"+idStr), 0, 366)
		if !ok {
			http.Error(w, "invalid days worked", http.StatusBadRequest)
			return
		}
		workedH, ok := parseWholeField(formValueWithAlias(r.Form, "worked_hours_"+idStr, "hours_worked_"+idStr), 0, 7)
		if !ok {
			http.Error(w, "invalid hours worked", http.StatusBadRequest)
			return
		}
		// 8 hours = 1 day
		scheduled := schedD + (schedH / 8.0)
		paid := paidD + (paidH / 8.0)
		worked := workedD + (workedH / 8.0)
		if scheduled <= 0 || scheduled > 366 || paid < 0 || paid > scheduled ||
			worked < 0 || worked+paid > scheduled {
			http.Error(w, "invalid attendance days", http.StatusBadRequest)
			return
		}
		// Pin/source are set server-side; the form only supplies day/hour values.
		records = append(records, domain.AttendanceRecord{
			PeriodID: periodID, EmployeeID: empID,
			ScheduledDays: scheduled, PaidNotWorkedDays: paid, WorkedDays: worked,
			Pinned: true, Source: store.AttendanceSourceManual,
		})
	}
	for _, rec := range records {
		if _, err := s.store.UpsertAttendance(r.Context(), rec); err != nil {
			s.fail(w, err)
			return
		}
	}
	http.Redirect(w, r, "/attendance?period="+strconv.FormatInt(periodID, 10)+"&saved=1", http.StatusSeeOther)
}

func (s *Server) resetAttendance(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	periodID, err := strconv.ParseInt(r.FormValue("period_id"), 10, 64)
	if err != nil || periodID <= 0 {
		http.Error(w, "invalid period", http.StatusBadRequest)
		return
	}
	rawEmployeeID := r.FormValue("reset_employee_id")
	if rawEmployeeID == "" {
		rawEmployeeID = r.FormValue("employee_id")
	}
	employeeID, err := strconv.ParseInt(rawEmployeeID, 10, 64)
	if err != nil || employeeID <= 0 {
		http.Error(w, "invalid employee", http.StatusBadRequest)
		return
	}
	if _, err := s.store.UnpinAttendance(r.Context(), periodID, employeeID); err != nil {
		switch {
		case errors.Is(err, store.ErrPayPeriodNotFound):
			http.Error(w, fmt.Sprintf("pay period %d not found", periodID), http.StatusNotFound)
		case strings.Contains(err.Error(), "employee"):
			http.Error(w, err.Error(), http.StatusNotFound)
		default:
			s.fail(w, err)
		}
		return
	}
	http.Redirect(w, r, "/attendance?period="+strconv.FormatInt(periodID, 10)+"&saved=1", http.StatusSeeOther)
}
