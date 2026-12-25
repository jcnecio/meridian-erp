package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"erp/internal/domain"
)

// Memory is an in-process Store used for demos and tests. It is safe for
// concurrent use and can be seeded with realistic sample data.
type Memory struct {
	mu                 sync.RWMutex
	customers          []domain.Customer
	suppliers          []domain.Supplier
	items              []domain.Item
	orders             []domain.SalesOrder
	invoices           []domain.Invoice
	employees          []domain.Employee
	movements          []domain.StockMovement
	attachments        []domain.Attachment
	employeesPH        []domain.EmployeePH
	payPeriods         []domain.PayPeriod
	payrollRuns        []domain.PayrollRun
	payslips           []domain.Payslip
	attendance         []domain.AttendanceRecord
	holidays           []domain.Holiday
	workSchedules      []domain.WorkSchedule
	nextCustID         int64
	nextMoveID         int64
	nextAttachID       int64
	nextEmployeePHID   int64
	nextPayPeriodID    int64
	nextPayrollRunID   int64
	nextPayslipID      int64
	nextAttendanceID   int64
	nextHolidayID      int64
	nextWorkScheduleID int64
}

func NewMemory(seed bool) *Memory {
	m := &Memory{nextCustID: 1, nextMoveID: 1, nextAttachID: 1, nextEmployeePHID: 1, nextPayPeriodID: 1, nextPayrollRunID: 1, nextPayslipID: 1, nextAttendanceID: 1, nextHolidayID: 1, nextWorkScheduleID: 1}
	if seed {
		m.seed()
		m.seedPayroll()
	}
	return m
}

func (m *Memory) seed() {
	now := time.Now()
	m.customers = []domain.Customer{
		{ID: 1, Code: "C-1001", Name: "Aurora Interiors", Email: "hello@aurora.example", City: "Portland", CreatedAt: now.AddDate(0, -6, 0)},
		{ID: 2, Code: "C-1002", Name: "Bluebird Foods", Email: "ops@bluebird.example", City: "Austin", CreatedAt: now.AddDate(0, -4, 0)},
		{ID: 3, Code: "C-1003", Name: "Cedar & Pine Co.", Email: "sales@cedar.example", City: "Denver", CreatedAt: now.AddDate(0, -3, 0)},
		{ID: 4, Code: "C-1004", Name: "Delta Logistics", Email: "procure@delta.example", City: "Chicago", CreatedAt: now.AddDate(0, -1, 0)},
	}
	m.suppliers = []domain.Supplier{
		{ID: 1, Name: "Northwind Materials", Email: "orders@northwind.example"},
		{ID: 2, Name: "Sunrise Components", Email: "b2b@sunrise.example"},
		{ID: 3, Name: "Atlas Packaging", Email: "hello@atlas.example"},
	}
	m.items = []domain.Item{
		{ID: 1, SKU: "SKU-101", Name: "Oak Desk Lamp", Unit: "each", PriceCents: 8900, OnHand: 42, ReorderAt: 15},
		{ID: 2, SKU: "SKU-102", Name: "Linen Chair", Unit: "each", PriceCents: 24500, OnHand: 8, ReorderAt: 10},
		{ID: 3, SKU: "SKU-103", Name: "Walnut Shelf", Unit: "each", PriceCents: 15900, OnHand: 64, ReorderAt: 20},
		{ID: 4, SKU: "SKU-104", Name: "Ceramic Planter", Unit: "each", PriceCents: 3200, OnHand: 5, ReorderAt: 12},
		{ID: 5, SKU: "SKU-105", Name: "Cotton Throw", Unit: "each", PriceCents: 5600, OnHand: 120, ReorderAt: 30},
	}
	m.orders = []domain.SalesOrder{
		{ID: 1, Number: "SO-2451", Customer: "Aurora Interiors", Status: "confirmed", TotalCents: 124900, CreatedAt: now.AddDate(0, 0, -2)},
		{ID: 2, Number: "SO-2452", Customer: "Bluebird Foods", Status: "draft", TotalCents: 48900, CreatedAt: now.AddDate(0, 0, -1)},
		{ID: 3, Number: "SO-2453", Customer: "Cedar & Pine Co.", Status: "fulfilled", TotalCents: 320500, CreatedAt: now.AddDate(0, 0, -6)},
		{ID: 4, Number: "SO-2454", Customer: "Delta Logistics", Status: "confirmed", TotalCents: 71200, CreatedAt: now},
	}
	m.invoices = []domain.Invoice{
		{ID: 1, Number: "INV-8801", Customer: "Cedar & Pine Co.", Status: "paid", AmountCents: 320500, DueDate: now.AddDate(0, 0, -3)},
		{ID: 2, Number: "INV-8802", Customer: "Aurora Interiors", Status: "open", AmountCents: 124900, DueDate: now.AddDate(0, 0, 12)},
		{ID: 3, Number: "INV-8803", Customer: "Delta Logistics", Status: "overdue", AmountCents: 71200, DueDate: now.AddDate(0, 0, -2)},
		{ID: 4, Number: "INV-8804", Customer: "Bluebird Foods", Status: "open", AmountCents: 48900, DueDate: now.AddDate(0, 0, 20)},
	}
	m.employees = []domain.Employee{
		{ID: 1, Name: "Maya Chen", Department: "Finance", Role: "Controller"},
		{ID: 2, Name: "Jonas Weber", Department: "Operations", Role: "Warehouse Lead"},
		{ID: 3, Name: "Priya Nair", Department: "Sales", Role: "Account Executive"},
	}
	m.movements = []domain.StockMovement{
		{ID: 1, SKU: "SKU-101", Delta: 20, Reason: "Purchase receipt", At: now.AddDate(0, 0, -4)},
		{ID: 2, SKU: "SKU-102", Delta: -3, Reason: "Sales order SO-2451", At: now.AddDate(0, 0, -2)},
		{ID: 3, SKU: "SKU-104", Delta: -6, Reason: "Sales order SO-2453", At: now.AddDate(0, 0, -1)},
	}
	m.nextCustID = 5
	m.nextMoveID = 4
}

func (m *Memory) Dashboard(ctx context.Context) (domain.Dashboard, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	d := domain.Dashboard{}
	for _, inv := range m.invoices {
		switch inv.Status {
		case "paid":
			d.RevenueCents += inv.AmountCents
		case "open", "overdue":
			d.OutstandingCents += inv.AmountCents
		}
	}
	for _, o := range m.orders {
		if o.Status == "draft" || o.Status == "confirmed" {
			d.OpenOrders++
		}
	}
	for _, it := range m.items {
		if it.LowStock() {
			d.LowStockItems++
			d.LowStock = append(d.LowStock, it)
		}
	}
	recent := append([]domain.SalesOrder(nil), m.orders...)
	sort.Slice(recent, func(i, j int) bool { return recent[i].CreatedAt.After(recent[j].CreatedAt) })
	if len(recent) > 5 {
		recent = recent[:5]
	}
	d.RecentOrders = recent
	return d, nil
}

func (m *Memory) ListCustomers(ctx context.Context, q string) ([]domain.Customer, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	q = strings.ToLower(strings.TrimSpace(q))
	out := make([]domain.Customer, 0, len(m.customers))
	for _, c := range m.customers {
		if q == "" || strings.Contains(strings.ToLower(c.Name+" "+c.Email+" "+c.City+" "+c.Code), q) {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (m *Memory) CreateCustomer(ctx context.Context, c domain.Customer) (domain.Customer, error) {
	if strings.TrimSpace(c.Name) == "" {
		return domain.Customer{}, fmt.Errorf("customer name is required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c.ID = m.nextCustID
	m.nextCustID++
	if c.Code == "" {
		c.Code = fmt.Sprintf("C-%d", 1000+c.ID)
	}
	c.CreatedAt = time.Now()
	m.customers = append(m.customers, c)
	return c, nil
}

func (m *Memory) ListItems(ctx context.Context, q string) ([]domain.Item, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	q = strings.ToLower(strings.TrimSpace(q))
	out := make([]domain.Item, 0, len(m.items))
	for _, it := range m.items {
		if q == "" || strings.Contains(strings.ToLower(it.Name+" "+it.SKU), q) {
			out = append(out, it)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SKU < out[j].SKU })
	return out, nil
}

func (m *Memory) AdjustStock(ctx context.Context, itemID int64, delta int, reason string) (domain.Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.items {
		if m.items[i].ID != itemID {
			continue
		}
		m.items[i].OnHand += delta
		if m.items[i].OnHand < 0 {
			m.items[i].OnHand = 0
		}
		if reason == "" {
			reason = "Manual adjustment"
		}
		m.movements = append(m.movements, domain.StockMovement{
			ID: m.nextMoveID, SKU: m.items[i].SKU, Delta: delta, Reason: reason, At: time.Now(),
		})
		m.nextMoveID++
		return m.items[i], nil
	}
	return domain.Item{}, fmt.Errorf("item %d not found", itemID)
}

func (m *Memory) ListStockMovements(ctx context.Context, limit int) ([]domain.StockMovement, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := append([]domain.StockMovement(nil), m.movements...)
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Memory) ListSalesOrders(ctx context.Context) ([]domain.SalesOrder, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := append([]domain.SalesOrder(nil), m.orders...)
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (m *Memory) ListSuppliers(ctx context.Context) ([]domain.Supplier, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]domain.Supplier(nil), m.suppliers...), nil
}

func (m *Memory) ListInvoices(ctx context.Context) ([]domain.Invoice, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := append([]domain.Invoice(nil), m.invoices...)
	sort.Slice(out, func(i, j int) bool { return out[i].DueDate.Before(out[j].DueDate) })
	return out, nil
}

func (m *Memory) ListEmployees(ctx context.Context) ([]domain.Employee, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]domain.Employee(nil), m.employees...), nil
}

func (m *Memory) Ping(ctx context.Context) error { return nil }
func (m *Memory) Close() error                   { return nil }
