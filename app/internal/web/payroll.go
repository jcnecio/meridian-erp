package web

import (
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"erp/internal/domain"
	"erp/internal/store"
)

func (s *Server) payroll(w http.ResponseWriter, r *http.Request) {
	employees, err := s.store.ListEmployeesPH(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	periods, err := s.store.ListPayPeriods(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	runs, err := s.store.ListPayrollRuns(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	periodsWithRuns := map[int64]bool{}
	for _, run := range runs {
		periodsWithRuns[run.PeriodID] = true
	}
	var activeRun *domain.PayrollRun
	if idStr := r.URL.Query().Get("run"); idStr != "" {
		id, _ := strconv.ParseInt(idStr, 10, 64)
		run, err := s.store.GetPayrollRun(r.Context(), id)
		if err == nil {
			activeRun = &run
		}
	}
	s.tmpl.render(w, "payroll", viewData{
		Title: "Payroll (PH)", Active: "payroll", Backend: s.backend,
		EmployeesPH: employees, PayPeriods: periods, PayrollRuns: runs, ActiveRun: activeRun, EnabledModules: s.modules,
		PeriodsWithRuns: periodsWithRuns,
	})
}

func (s *Server) deletePayPeriod(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "invalid period id", http.StatusBadRequest)
		return
	}
	if err := s.store.DeletePayPeriod(r.Context(), id); err != nil {
		switch {
		case errors.Is(err, store.ErrPayPeriodNotFound):
			http.Error(w, "payroll period not found", http.StatusNotFound)
		case errors.Is(err, store.ErrPayPeriodHasRuns):
			http.Error(w, fmt.Sprintf("cannot delete pay period %d: it has payroll runs; delete draft runs first", id), http.StatusConflict)
		default:
			s.fail(w, err)
		}
		return
	}
	s.log.Info("payroll period deleted", "period_id", id)
	http.Redirect(w, r, "/payroll?msg=period-deleted", http.StatusSeeOther)
}

func (s *Server) createPayPeriod(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	p := domain.PayPeriod{
		Code:      strings.TrimSpace(r.FormValue("code")),
		Frequency: domain.PayFrequency(strings.TrimSpace(r.FormValue("frequency"))),
	}
	p.StartDate, _ = time.Parse("2006-01-02", r.FormValue("start_date"))
	p.EndDate, _ = time.Parse("2006-01-02", r.FormValue("end_date"))
	p.PayDate, _ = time.Parse("2006-01-02", r.FormValue("pay_date"))
	if _, err := s.store.CreatePayPeriod(r.Context(), p); err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, "/payroll?msg=period-created", http.StatusSeeOther)
}

func (s *Server) createPayrollRun(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	periodID, _ := strconv.ParseInt(r.FormValue("period_id"), 10, 64)
	run, err := s.store.CreatePayrollRun(r.Context(), periodID)
	if err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, "/payroll?run="+strconv.FormatInt(run.ID, 10)+"&msg=run-created", http.StatusSeeOther)
}

func (s *Server) finalizePayrollRun(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	run, err := s.store.FinalizePayrollRun(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, "/payroll?run="+strconv.FormatInt(run.ID, 10)+"&msg=run-finalized", http.StatusSeeOther)
}

func (s *Server) payrollRunPartial(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.URL.Query().Get("run"), 10, 64)
	run, err := s.store.GetPayrollRun(r.Context(), id)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	s.tmpl.partial(w, "payroll_run", viewData{ActiveRun: &run})
}

func (s *Server) deletePayrollRun(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.store.DeletePayrollRun(r.Context(), id); err != nil {
		// show error as a simple bad request page fragment-ish redirect with message in query is overkill; keep simple
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/payroll?msg=run-deleted", http.StatusSeeOther)
}

func (s *Server) exportPayrollRun(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	run, err := s.store.GetPayrollRun(r.Context(), id)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=payroll-run-%d.csv", run.ID))
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"RunID", "Period", "Status", "RuleVersion", "EmployeeCode", "EmployeeName", "Department", "BaseMonthlyCentavos", "DaysWorked", "WorkDays", "BasicPayCentavos", "TaxableAllowanceCentavos", "NontaxableAllowanceCentavos", "GrossCentavos", "SSS_EE", "SSS_ER", "PhilHealth_EE", "PhilHealth_ER", "PagIBIG_EE", "PagIBIG_ER", "WithholdingTax", "OtherDeductions", "NetPay"})
	for _, l := range run.Lines {
		_ = cw.Write([]string{
			strconv.FormatInt(run.ID, 10), run.PeriodCode, string(run.Status), run.RuleVersion,
			l.EmployeeCode, l.EmployeeName, l.Department,
			i64(l.BaseMonthly), fmt.Sprintf("%.3f", l.DaysWorked), fmt.Sprintf("%.3f", l.WorkDays), i64(l.BasicPay), i64(l.TaxableAllowance), i64(l.NontaxableAllowance), i64(l.GrossPay), i64(l.SSSEmployee), i64(l.SSSEmployer), i64(l.PhilHealthEE), i64(l.PhilHealthER), i64(l.PagIBIGEE), i64(l.PagIBIGER), i64(l.WithholdingTax), i64(l.OtherDeductions), i64(l.NetPay),
		})
	}
	_ = cw.Write([]string{"TOTAL", "", "", "", "", "", "", "", "", "", "", "", "", i64(run.Totals.Gross), i64(run.Totals.SSS), i64(run.Totals.EmployerSSS), i64(run.Totals.PhilHealth), i64(run.Totals.EmployerPH), i64(run.Totals.PagIBIG), i64(run.Totals.EmployerPI), i64(run.Totals.Tax), "", i64(run.Totals.Net)})
	cw.Flush()
}

func i64(v int64) string { return strconv.FormatInt(v, 10) }
