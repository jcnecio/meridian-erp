// Package store defines the persistence boundary for the ERP suite.
// Handlers depend on Store, never on a concrete database, so the demo can
// run in-memory while production uses PostgreSQL.
package store

import (
	"context"

	"erp/internal/domain"
)

type Store interface {
	Dashboard(ctx context.Context) (domain.Dashboard, error)

	ListCustomers(ctx context.Context, q string) ([]domain.Customer, error)
	CreateCustomer(ctx context.Context, c domain.Customer) (domain.Customer, error)

	ListItems(ctx context.Context, q string) ([]domain.Item, error)
	AdjustStock(ctx context.Context, itemID int64, delta int, reason string) (domain.Item, error)
	ListStockMovements(ctx context.Context, limit int) ([]domain.StockMovement, error)

	ListSalesOrders(ctx context.Context) ([]domain.SalesOrder, error)
	ListSuppliers(ctx context.Context) ([]domain.Supplier, error)
	ListInvoices(ctx context.Context) ([]domain.Invoice, error)
	ListEmployees(ctx context.Context) ([]domain.Employee, error)

	ListAttachments(ctx context.Context, limit int) ([]domain.Attachment, error)
	CreateAttachment(ctx context.Context, a domain.Attachment) (domain.Attachment, error)
	GetAttachment(ctx context.Context, id int64) (domain.Attachment, error)
	DeleteAttachment(ctx context.Context, id int64) error

	PayrollStore

	Ping(ctx context.Context) error
	Close() error
}
