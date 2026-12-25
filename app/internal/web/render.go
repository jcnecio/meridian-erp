package web

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"math"
	"net/http"
	"path"
	"strings"
	"time"

	"erp/internal/domain"
	"erp/internal/payroll"
)

//go:embed templates
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// viewData is the union of everything the pages render. A scaffold favors a
// single struct over per-page types; split it as the suite grows.
type viewData struct {
	Title          string
	Active         string
	Backend        string
	BlobBackend    string
	Query          string
	EnabledModules map[string]bool

	Dashboard       domain.Dashboard
	Customers       []domain.Customer
	Items           []domain.Item
	Orders          []domain.SalesOrder
	Suppliers       []domain.Supplier
	Invoices        []domain.Invoice
	Employees       []domain.Employee
	Movements       []domain.StockMovement
	Attachments     []domain.Attachment
	EmployeesPH     []domain.EmployeePH
	PayPeriods      []domain.PayPeriod
	PayrollRuns     []domain.PayrollRun
	ActiveRun       *domain.PayrollRun
	PeriodsWithRuns map[int64]bool

	Attendance            []domain.AttendanceRecord
	AttendanceBreakdown   *payroll.CalendarBreakdown
	AttendanceSchedule    string
	AttendanceSaved       bool
	AttendanceSchedules   map[int64]string
	SelectedPeriodID      int64
	AttendanceCalendar    []CalMonth
	AttendancePeriodLabel string

	CalendarHolidays  []domain.Holiday
	CalendarSchedules []domain.WorkSchedule
	CalendarEmployees []domain.EmployeePH
	CalendarPolicy    payroll.CalendarPolicy
	CalendarSaved     bool
}

// CalMonth is one month grid on the attendance calendar view.
type CalMonth struct {
	Label string
	Weeks [][]CalCell
}

// CalCell is one day (or padding cell) in a CalMonth week row, Mon-Sun.
type CalCell struct {
	Date          time.Time
	Day           int
	Weekday       string
	DayType       string
	HolidayName   string
	Status        string
	Scheduled     bool
	PaidNotWorked bool
	InPeriod      bool
	Pad           bool
}

type toastMsg struct {
	Message string
	Kind    string
}

type templateSet struct {
	base  *template.Template
	pages map[string]*template.Template
}

func newTemplateSet(currencySymbol string) (*templateSet, error) {
	funcs := template.FuncMap{
		"money": func(v any) string { return moneyAny(v, currencySymbol) },
		"date":  func(t time.Time) string { return t.Format("2 Jan 2006") },
		"days":  func(t time.Time) string { return fmt.Sprintf("%+d", int(time.Until(t).Hours()/24)) },
		"delta": func(n int) string { return fmt.Sprintf("%+d", n) },
		"add64": func(a, b int64) int64 { return a + b },
		"fmtDays": func(v float64) string { // legacy
			if v == float64(int64(v)) {
				return fmt.Sprintf("%.0f", v)
			}
			return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", v), "0"), ".")
		},
		"daysHours": func(v float64) string {
			if v < 0 {
				v = 0
			}
			totalHours := int(math.Round(v * 8.0))
			d := totalHours / 8
			h := totalHours % 8
			if h == 0 {
				return fmt.Sprintf("%dd", d)
			}
			return fmt.Sprintf("%dd %dh", d, h)
		},
		"wholeDays": func(v float64) int {
			if v < 0 {
				v = 0
			}
			totalHours := int(math.Round(v * 8.0))
			return totalHours / 8
		},
		"remHours": func(v float64) int {
			if v < 0 {
				v = 0
			}
			totalHours := int(math.Round(v * 8.0))
			return totalHours % 8
		},
		"minusf": func(a, b float64) float64 {
			if a-b < 0 {
				return 0
			}
			return a - b
		},
		"fmtCSV": func(days []time.Weekday) string { return payroll.FormatWorkDays(days) },
		"weekdayList": func(v any) string {
			switch days := v.(type) {
			case string:
				parsed, err := payroll.ParseWorkDays(days)
				if err != nil {
					return days
				}
				return weekdayNames(parsed)
			case []time.Weekday:
				return weekdayNames(days)
			default:
				return ""
			}
		},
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

func moneyAny(v any, symbol string) string {
	var c int64
	switch n := v.(type) {
	case int64:
		c = n
	case int:
		c = int64(n)
	case int32:
		c = int64(n)
	case float64:
		c = int64(n)
	case string:
		// allow preformatted ints
		fmt.Sscanf(n, "%d", &c)
	default:
		c = 0
	}
	return money(c, symbol)
}

// money formats minor units using the configured currency symbol.
func money(c int64, symbol string) string {
	if symbol == "" {
		symbol = "₱"
	}
	sign := ""
	if c < 0 {
		sign = "-"
		c = -c
	}
	whole := c / 100
	cents := c % 100
	s := fmt.Sprintf("%d", whole)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return fmt.Sprintf("%s%s%s.%02d", sign, symbol, b.String(), cents)
}

func statusClass(status string) string {
	switch status {
	case "paid", "fulfilled", "finalized", "active":
		return "ok"
	case "open", "confirmed", "draft":
		return "info"
	case "overdue", "inactive":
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
