package web

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"erp/internal/domain"
)

//go:embed templates
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// viewData is the union of everything the pages render. A scaffold favors a
// single struct over per-page types; split it as the suite grows.
type viewData struct {
	Title       string
	Active      string
	Backend     string
	BlobBackend string
	Query       string

	Dashboard   domain.Dashboard
	Customers   []domain.Customer
	Items       []domain.Item
	Orders      []domain.SalesOrder
	Suppliers   []domain.Supplier
	Invoices    []domain.Invoice
	Employees   []domain.Employee
	Movements   []domain.StockMovement
	Attachments []domain.Attachment
}

type toastMsg struct {
	Message string
	Kind    string
}

type templateSet struct {
	base  *template.Template
	pages map[string]*template.Template
}

func newTemplateSet() (*templateSet, error) {
	funcs := template.FuncMap{
		"money":  money,
		"date":   func(t time.Time) string { return t.Format("2 Jan 2006") },
		"days":   func(t time.Time) string { return fmt.Sprintf("%+d", int(time.Until(t).Hours()/24)) },
		"delta":  func(n int) string { return fmt.Sprintf("%+d", n) },
		"status": statusClass,
		"size":   humanSize,
	}

	base, err := template.New("root").Funcs(funcs).ParseFS(
		templateFS, "templates/layout.html", "templates/partials/*.html")
	if err != nil {
		return nil, err
	}

	files, err := fs.Glob(templateFS, "templates/pages/*.html")
	if err != nil {
		return nil, err
	}
	ts := &templateSet{base: base, pages: map[string]*template.Template{}}
	for _, file := range files {
		name := strings.TrimSuffix(path.Base(file), ".html")
		clone, err := base.Clone()
		if err != nil {
			return nil, err
		}
		if _, err := clone.ParseFS(templateFS, file); err != nil {
			return nil, fmt.Errorf("parse %s: %w", file, err)
		}
		ts.pages[name] = clone
	}
	return ts, nil
}

func (t *templateSet) render(w http.ResponseWriter, page string, data viewData) {
	tmpl, ok := t.pages[page]
	if !ok {
		http.Error(w, "unknown page: "+page, http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "layout", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

func (t *templateSet) partial(w http.ResponseWriter, name string, data any) {
	var buf bytes.Buffer
	if err := t.base.ExecuteTemplate(&buf, name, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

// money formats minor units as $1,234.56.
func money(c int64) string {
	sign := ""
	if c < 0 {
		sign = "-"
		c = -c
	}
	dollars := c / 100
	cents := c % 100
	s := fmt.Sprintf("%d", dollars)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return fmt.Sprintf("%s$%s.%02d", sign, b.String(), cents)
}

func statusClass(status string) string {
	switch status {
	case "paid", "fulfilled":
		return "ok"
	case "open", "confirmed":
		return "info"
	case "overdue":
		return "danger"
	default:
		return "muted"
	}
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for n >= div*unit && exp < 3 {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGT"[exp])
}
