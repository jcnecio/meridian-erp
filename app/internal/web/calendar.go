package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"erp/internal/domain"
	"erp/internal/payroll"
	"erp/internal/store"
)

func (s *Server) calendarPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	holidays, err := s.store.ListHolidays(ctx, 1)
	if err != nil {
		s.fail(w, err)
		return
	}
	schedules, err := s.store.ListWorkSchedules(ctx, 1)
	if err != nil {
		s.fail(w, err)
		return
	}
	employees, err := s.store.ListEmployeesPH(ctx)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.tmpl.render(w, "calendar", viewData{
		Title: "Holidays & schedules", Active: "calendar", Backend: s.backend, EnabledModules: s.modules,
		CalendarHolidays: holidays, CalendarSchedules: schedules, CalendarEmployees: employees,
		CalendarPolicy: payroll.DefaultCalendarPolicy(),
		CalendarSaved:  r.URL.Query().Get("saved") == "1",
	})
}

func formBool(values map[string][]string, key string) bool {
	v, ok := values[key]
	if !ok || len(v) == 0 {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(v[0])) {
	case "on", "1", "true", "yes":
		return true
	default:
		return false
	}
}

func (s *Server) saveCalendarHoliday(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	var id int64
	if raw := strings.TrimSpace(r.FormValue("id")); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 0 {
			http.Error(w, "invalid holiday id", http.StatusBadRequest)
			return
		}
		id = v
	}
	d, err := time.Parse("2006-01-02", strings.TrimSpace(r.FormValue("holiday_date")))
	if err != nil {
		http.Error(w, "invalid holiday date", http.StatusBadRequest)
		return
	}
	h := domain.Holiday{
		ID: id, OrgID: 1, Date: d,
		Name:   strings.TrimSpace(r.FormValue("name")),
		Kind:   strings.TrimSpace(r.FormValue("kind")),
		Scope:  strings.TrimSpace(r.FormValue("scope")),
		Active: formBool(r.Form, "active"),
	}
	if _, err := s.store.UpsertHoliday(r.Context(), h); err != nil {
		switch {
		case errors.Is(err, store.ErrHolidayNotFound):
			http.Error(w, "holiday not found", http.StatusNotFound)
		default:
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
		return
	}
	http.Redirect(w, r, "/calendar?saved=1", http.StatusSeeOther)
}

func (s *Server) deleteCalendarHoliday(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid holiday id", http.StatusBadRequest)
		return
	}
	if err := s.store.DeleteHoliday(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrHolidayNotFound) {
			http.Error(w, "holiday not found", http.StatusNotFound)
			return
		}
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, "/calendar?saved=1", http.StatusSeeOther)
}

// formWorkDays accepts day-name checkboxes (name="work_days" value="1".."7")
// or a single ISO weekday CSV value for programmatic/legacy callers.
func formWorkDays(values map[string][]string) string {
	raw := values["work_days"]
	if len(raw) == 0 {
		return ""
	}
	if len(raw) == 1 && strings.Contains(raw[0], ",") {
		return strings.TrimSpace(raw[0])
	}
	return strings.Join(raw, ",")
}

func (s *Server) saveCalendarSchedule(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	var id int64
	if raw := strings.TrimSpace(r.FormValue("id")); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 0 {
			http.Error(w, "invalid schedule id", http.StatusBadRequest)
			return
		}
		id = v
	}
	hours, err := strconv.ParseFloat(strings.TrimSpace(r.FormValue("hours_per_day")), 64)
	if err != nil {
		http.Error(w, "invalid hours per day", http.StatusBadRequest)
		return
	}
	sc := domain.WorkSchedule{
		ID: id, OrgID: 1,
		Name:        strings.TrimSpace(r.FormValue("name")),
		WorkDays:    formWorkDays(r.Form),
		HoursPerDay: hours,
		IsDefault:   formBool(r.Form, "is_default"),
		Active:      formBool(r.Form, "active"),
	}
	if _, err := s.store.UpsertWorkSchedule(r.Context(), sc); err != nil {
		switch {
		case errors.Is(err, store.ErrWorkScheduleNotFound):
			http.Error(w, "work schedule not found", http.StatusNotFound)
		default:
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
		return
	}
	http.Redirect(w, r, "/calendar?saved=1", http.StatusSeeOther)
}

func (s *Server) deleteCalendarSchedule(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid schedule id", http.StatusBadRequest)
		return
	}
	if err := s.store.DeleteWorkSchedule(r.Context(), id); err != nil {
		switch {
		case errors.Is(err, store.ErrWorkScheduleInUse):
			http.Error(w, fmt.Sprintf("work schedule %d is assigned to employees", id), http.StatusConflict)
		case errors.Is(err, store.ErrWorkScheduleNotFound):
			http.Error(w, "work schedule not found", http.StatusNotFound)
		default:
			s.fail(w, err)
		}
		return
	}
	http.Redirect(w, r, "/calendar?saved=1", http.StatusSeeOther)
}

func (s *Server) setEmployeeSchedule(w http.ResponseWriter, r *http.Request) {
	employeeID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || employeeID <= 0 {
		http.Error(w, "invalid employee id", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	var scheduleID int64
	if raw := strings.TrimSpace(r.FormValue("work_schedule_id")); raw != "" {
		scheduleID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || scheduleID < 0 {
			http.Error(w, "invalid work schedule id", http.StatusBadRequest)
			return
		}
	}
	if _, err := s.store.SetEmployeeWorkSchedule(r.Context(), employeeID, scheduleID); err != nil {
		switch {
		case errors.Is(err, store.ErrWorkScheduleNotFound):
			http.Error(w, err.Error(), http.StatusNotFound)
		case strings.Contains(err.Error(), "employee"):
			http.Error(w, err.Error(), http.StatusNotFound)
		default:
			s.fail(w, err)
		}
		return
	}
	http.Redirect(w, r, "/calendar?saved=1", http.StatusSeeOther)
}
