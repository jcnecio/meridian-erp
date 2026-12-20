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
}

func New(s store.Store, blobs blob.Store, log *slog.Logger, backend, blobBackend string) (*Server, error) {
	ts, err := newTemplateSet()
	if err != nil {
		return nil, err
	}
	return &Server{store: s, blobs: blobs, tmpl: ts, log: log, backend: backend, blobBackend: blobBackend}, nil
}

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
	mux.HandleFunc("GET /people", s.people)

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
