package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"erp/internal/domain"
)

// Postgres is the production Store backed by PostgreSQL.
type Postgres struct {
	pool *pgxpool.Pool
}

// OpenPostgres connects, runs migrations, and optionally seeds demo data.
func OpenPostgres(ctx context.Context, url string, seed bool) (*Postgres, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	if err := Migrate(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	p := &Postgres{pool: pool}
	if seed {
		if err := p.seed(ctx); err != nil {
			pool.Close()
			return nil, fmt.Errorf("seed: %w", err)
		}
		if err := p.seedPayroll(ctx); err != nil {
			pool.Close()
			return nil, fmt.Errorf("seed payroll: %w", err)
		}
	}
	return p, nil
}

func (p *Postgres) seed(ctx context.Context) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Serialize seeding so concurrent replicas cannot double-insert.
	if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(7482501)`); err != nil {
		return err
	}
	var count int
	if err := tx.QueryRow(ctx, `select count(*) from customers`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return tx.Rollback(ctx)
	}

	if _, err := tx.Exec(ctx, `
		insert into customers (code, name, email, city) values
		('C-1001','Aurora Interiors','hello@aurora.example','Portland'),
		('C-1002','Bluebird Foods','ops@bluebird.example','Austin'),
		('C-1003','Cedar & Pine Co.','sales@cedar.example','Denver'),
		('C-1004','Delta Logistics','procure@delta.example','Chicago')`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		insert into suppliers (name, email) values
		('Northwind Materials','orders@northwind.example'),
		('Sunrise Components','b2b@sunrise.example'),
		('Atlas Packaging','hello@atlas.example')`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		insert into items (sku, name, unit, price_cents, on_hand, reorder_at) values
		('SKU-101','Oak Desk Lamp','each',8900,42,15),
		('SKU-102','Linen Chair','each',24500,8,10),
		('SKU-103','Walnut Shelf','each',15900,64,20),
		('SKU-104','Ceramic Planter','each',3200,5,12),
		('SKU-105','Cotton Throw','each',5600,120,30)`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		insert into sales_orders (number, customer_id, status, total_cents, created_at) values
		('SO-2451',(select id from customers where code='C-1001'),'confirmed',124900,now()-interval '2 days'),
		('SO-2452',(select id from customers where code='C-1002'),'draft',48900,now()-interval '1 day'),
		('SO-2453',(select id from customers where code='C-1003'),'fulfilled',320500,now()-interval '6 days'),
		('SO-2454',(select id from customers where code='C-1004'),'confirmed',71200,now())`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		insert into invoices (number, customer_id, status, amount_cents, due_date) values
		('INV-8801',(select id from customers where code='C-1003'),'paid',320500,current_date-3),
		('INV-8802',(select id from customers where code='C-1001'),'open',124900,current_date+12),
		('INV-8803',(select id from customers where code='C-1004'),'overdue',71200,current_date-2),
		('INV-8804',(select id from customers where code='C-1002'),'open',48900,current_date+20)`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		insert into employees (name, department, role) values
		('Maya Chen','Finance','Controller'),
		('Jonas Weber','Operations','Warehouse Lead'),
		('Priya Nair','Sales','Account Executive')`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		insert into stock_movements (item_id, delta, reason, created_at) values
		((select id from items where sku='SKU-101'),20,'Purchase receipt',now()-interval '4 days'),
		((select id from items where sku='SKU-102'),-3,'Sales order SO-2451',now()-interval '2 days'),
		((select id from items where sku='SKU-104'),-6,'Sales order SO-2453',now()-interval '1 day')`); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

func (p *Postgres) Dashboard(ctx context.Context) (domain.Dashboard, error) {
	var d domain.Dashboard
	if err := p.pool.QueryRow(ctx,
		`select coalesce(sum(amount_cents),0) from invoices where status = 'paid'`,
	).Scan(&d.RevenueCents); err != nil {
		return d, err
	}
	if err := p.pool.QueryRow(ctx,
		`select coalesce(sum(amount_cents),0) from invoices where status in ('open','overdue')`,
	).Scan(&d.OutstandingCents); err != nil {
		return d, err
	}
	if err := p.pool.QueryRow(ctx,
		`select count(*) from sales_orders where status in ('draft','confirmed')`,
	).Scan(&d.OpenOrders); err != nil {
		return d, err
	}

	rows, err := p.pool.Query(ctx,
		`select id, sku, name, unit, price_cents, on_hand, reorder_at
		 from items where on_hand <= reorder_at order by on_hand asc`)
	if err != nil {
		return d, err
	}
	defer rows.Close()
	for rows.Next() {
		var it domain.Item
		if err := rows.Scan(&it.ID, &it.SKU, &it.Name, &it.Unit, &it.PriceCents, &it.OnHand, &it.ReorderAt); err != nil {
			return d, err
		}
		d.LowStock = append(d.LowStock, it)
	}
	d.LowStockItems = len(d.LowStock)

	orders, err := p.ListSalesOrders(ctx)
	if err != nil {
		return d, err
	}
	if len(orders) > 5 {
		orders = orders[:5]
	}
	d.RecentOrders = orders
	return d, nil
}

func (p *Postgres) ListCustomers(ctx context.Context, q string) ([]domain.Customer, error) {
	rows, err := p.pool.Query(ctx, `
		select id, code, name, email, city, created_at
		from customers
		where $1 = '' or name ilike '%'||$1||'%' or email ilike '%'||$1||'%'
		   or city ilike '%'||$1||'%' or code ilike '%'||$1||'%'
		order by name`, strings.TrimSpace(q))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Customer
	for rows.Next() {
		var c domain.Customer
		if err := rows.Scan(&c.ID, &c.Code, &c.Name, &c.Email, &c.City, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (p *Postgres) CreateCustomer(ctx context.Context, c domain.Customer) (domain.Customer, error) {
	if strings.TrimSpace(c.Name) == "" {
		return domain.Customer{}, fmt.Errorf("customer name is required")
	}
	if c.Code == "" {
		c.Code = "C-" + fmt.Sprint(time.Now().UnixNano()%100000)
	}
	err := p.pool.QueryRow(ctx, `
		insert into customers (code, name, email, city)
		values ($1,$2,$3,$4)
		returning id, created_at`, c.Code, c.Name, c.Email, c.City,
	).Scan(&c.ID, &c.CreatedAt)
	return c, err
}

func (p *Postgres) ListItems(ctx context.Context, q string) ([]domain.Item, error) {
	rows, err := p.pool.Query(ctx, `
		select id, sku, name, unit, price_cents, on_hand, reorder_at
		from items
		where $1 = '' or name ilike '%'||$1||'%' or sku ilike '%'||$1||'%'
		order by sku`, strings.TrimSpace(q))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Item
	for rows.Next() {
		var it domain.Item
		if err := rows.Scan(&it.ID, &it.SKU, &it.Name, &it.Unit, &it.PriceCents, &it.OnHand, &it.ReorderAt); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (p *Postgres) AdjustStock(ctx context.Context, itemID int64, delta int, reason string) (domain.Item, error) {
	if reason == "" {
		reason = "Manual adjustment"
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return domain.Item{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var it domain.Item
	err = tx.QueryRow(ctx, `
		update items set on_hand = greatest(on_hand + $2, 0)
		where id = $1
		returning id, sku, name, unit, price_cents, on_hand, reorder_at`, itemID, delta,
	).Scan(&it.ID, &it.SKU, &it.Name, &it.Unit, &it.PriceCents, &it.OnHand, &it.ReorderAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return domain.Item{}, fmt.Errorf("item %d not found", itemID)
		}
		return domain.Item{}, err
	}
	if _, err := tx.Exec(ctx, `
		insert into stock_movements (item_id, delta, reason) values ($1,$2,$3)`,
		itemID, delta, reason); err != nil {
		return domain.Item{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Item{}, err
	}
	return it, nil
}

func (p *Postgres) ListStockMovements(ctx context.Context, limit int) ([]domain.StockMovement, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := p.pool.Query(ctx, `
		select m.id, i.sku, m.delta, m.reason, m.created_at
		from stock_movements m join items i on i.id = m.item_id
		order by m.created_at desc limit $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.StockMovement
	for rows.Next() {
		var mv domain.StockMovement
		if err := rows.Scan(&mv.ID, &mv.SKU, &mv.Delta, &mv.Reason, &mv.At); err != nil {
			return nil, err
		}
		out = append(out, mv)
	}
	return out, rows.Err()
}

func (p *Postgres) ListSalesOrders(ctx context.Context) ([]domain.SalesOrder, error) {
	rows, err := p.pool.Query(ctx, `
		select o.id, o.number, c.name, o.status, o.total_cents, o.created_at
		from sales_orders o join customers c on c.id = o.customer_id
		order by o.created_at desc`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.SalesOrder
	for rows.Next() {
		var o domain.SalesOrder
		if err := rows.Scan(&o.ID, &o.Number, &o.Customer, &o.Status, &o.TotalCents, &o.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (p *Postgres) ListSuppliers(ctx context.Context) ([]domain.Supplier, error) {
	rows, err := p.pool.Query(ctx, `select id, name, email from suppliers order by name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Supplier
	for rows.Next() {
		var s domain.Supplier
		if err := rows.Scan(&s.ID, &s.Name, &s.Email); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (p *Postgres) ListInvoices(ctx context.Context) ([]domain.Invoice, error) {
	rows, err := p.pool.Query(ctx, `
		select v.id, v.number, c.name, v.status, v.amount_cents, v.due_date
		from invoices v join customers c on c.id = v.customer_id
		order by v.due_date asc`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Invoice
	for rows.Next() {
		var v domain.Invoice
		if err := rows.Scan(&v.ID, &v.Number, &v.Customer, &v.Status, &v.AmountCents, &v.DueDate); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (p *Postgres) ListEmployees(ctx context.Context) ([]domain.Employee, error) {
	rows, err := p.pool.Query(ctx, `select id, name, department, role from employees order by name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Employee
	for rows.Next() {
		var e domain.Employee
		if err := rows.Scan(&e.ID, &e.Name, &e.Department, &e.Role); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (p *Postgres) Ping(ctx context.Context) error { return p.pool.Ping(ctx) }
func (p *Postgres) Close() error                   { p.pool.Close(); return nil }
