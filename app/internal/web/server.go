package web

import (
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"erp/internal/blob"
	"erp/internal/store"
)

type Server struct {
	store       store.Store
	blobs       blob.Store
	tmpl        *templateSet
	log         *slog.Logger
	backend     string
	blobBackend string
	modules     map[string]bool
}

func New(s store.Store, blobs blob.Store, log *slog.Logger, backend, blobBackend string, modules []string, currencySymbol string) (*Server, error) {
	ts, err := newTemplateSet(currencySymbol)
	if err != nil {
		return nil, err
	}
	m := map[string]bool{}
	for _, id := range modules {
		m[id] = true
	}
	if len(m) == 0 { // default all
		for _, id := range []string{"dashboard", "sales", "inventory", "purchasing", "finance", "documents", "people", "attendance", "payroll_ph"} {
			m[id] = true
		}
	}
	return &Server{store: s, blobs: blobs, tmpl: ts, log: log, backend: backend, blobBackend: blobBackend, modules: m}, nil
}

func (s *Server) moduleEnabled(id string) bool { return s.modules[id] }

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	static, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /readyz", s.ready)

	mux.HandleFunc("GET /{$}", s.dashboard)
	mux.HandleFunc("GET /sales", s.sales)
	mux.HandleFunc("GET /sales/customers", s.customersTable)
	mux.HandleFunc("POST /sales/customers", s.createCustomer)
	mux.HandleFunc("GET /inventory", s.inventory)
	mux.HandleFunc("GET /inventory/items", s.itemsTable)
	mux.HandleFunc("POST /inventory/adjust", s.adjustStock)
	mux.HandleFunc("GET /purchasing", s.purchasing)
	mux.HandleFunc("GET /finance", s.finance)
	if s.moduleEnabled("people") {
		mux.HandleFunc("GET /people", s.people)
	}
	if s.moduleEnabled("attendance") {
		mux.HandleFunc("GET /attendance", s.attendance)
		mux.HandleFunc("POST /attendance", s.saveAttendance)
		mux.HandleFunc("POST /attendance/reset", s.resetAttendance)
		mux.HandleFunc("GET /calendar", s.calendarPage)
		mux.HandleFunc("POST /calendar/holidays", s.saveCalendarHoliday)
		mux.HandleFunc("POST /calendar/holidays/{id}/delete", s.deleteCalendarHoliday)
		mux.HandleFunc("POST /calendar/schedules", s.saveCalendarSchedule)
		mux.HandleFunc("POST /calendar/schedules/{id}/delete", s.deleteCalendarSchedule)
		mux.HandleFunc("POST /calendar/employees/{id}/schedule", s.setEmployeeSchedule)
	}
	if s.moduleEnabled("payroll_ph") {
		mux.HandleFunc("GET /payroll", s.payroll)
		mux.HandleFunc("POST /payroll/periods", s.createPayPeriod)
		mux.HandleFunc("POST /payroll/periods/{id}/delete", s.deletePayPeriod)
		mux.HandleFunc("POST /payroll/runs", s.createPayrollRun)
		mux.HandleFunc("POST /payroll/runs/{id}/finalize", s.finalizePayrollRun)
		mux.HandleFunc("POST /payroll/runs/{id}/delete", s.deletePayrollRun)
		mux.HandleFunc("GET /payroll/runs/{id}/export", s.exportPayrollRun)
		mux.HandleFunc("GET /payroll/run", s.payrollRunPartial)
	}

	mux.HandleFunc("GET /documents", s.documents)
	mux.HandleFunc("GET /documents/list", s.attachmentsTable)
	mux.HandleFunc("POST /documents", s.uploadDocument)
	mux.HandleFunc("GET /documents/{id}", s.downloadDocument)
	mux.HandleFunc("POST /documents/{id}/delete", s.deleteDocument)

	return s.withLogging(mux)
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ping(r.Context()); err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ready"))
}

func (s *Server) withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		s.log.Info("request", "method", r.Method, "path", r.URL.Path, "dur", time.Since(start))
	})
}
