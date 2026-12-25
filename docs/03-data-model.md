# 03 | Data model

PostgreSQL is the system of record. The schema is deliberately conventional:
integer keys, foreign keys, check-free simple types, and append-only ledgers for
anything financial or stock-related.

## Entity map

```mermaid
erDiagram
    CUSTOMERS ||--o{ SALES_ORDERS : places
    CUSTOMERS ||--o{ INVOICES : billed_to
    SALES_ORDERS ||--o{ SALES_ORDER_LINES : has
    ITEMS ||--o{ SALES_ORDER_LINES : sold_as
    ITEMS ||--o{ STOCK_MOVEMENTS : moves
    SUPPLIERS ||--o{ PURCHASE_ORDERS : receives
    PURCHASE_ORDERS ||--o{ PURCHASE_ORDER_LINES : has
    PURCHASE_ORDERS ||--o{ GOODS_RECEIPTS : fulfilled_by
    INVOICES ||--o{ INVOICE_LINES : has
    INVOICES ||--o{ PAYMENTS : settled_by
    DEPARTMENTS ||--o{ EMPLOYEES : employs
    JOURNAL_ENTRIES ||--o{ JOURNAL_LINES : has
```

## Conventions

| Rule | Detail |
| --- | --- |
| Money | `bigint` minor units (`price_cents`, `total_cents`); never floating point |
| Time | `timestamptz`, stored UTC; date-only fields use `date` |
| Keys | `bigserial` internal IDs; document numbers are separate unique text |
| Ledgers | `stock_movements`, `journal_lines` are append-only |
| Soft delete | Master data gets `active boolean`; documents get `voided_at` |
| Tenancy | add `org_id bigint` to every business table (milestone 2) |
| Audit | add `created_at`, `updated_at`, and an `audit_log` (milestone 2) |
| Naming | plural snake_case tables, singular module prefixes (`sales_orders`) |

## Implemented tables

### customers

| Column | Type | Notes |
| --- | --- | --- |
| id | bigserial PK | |
| code | text unique | human code, e.g. `C-1001` |
| name | text | searchable |
| email | text | |
| city | text | |
| created_at | timestamptz | default `now()` |

### suppliers

`id`, `name`, `email`. Extend with `payment_terms`, `lead_time_days`,
`currency`, `tax_id`.

### items

| Column | Type | Notes |
| --- | --- | --- |
| id | bigserial PK | |
| sku | text unique | |
| name | text | |
| unit | text | each / box / kg |
| price_cents | bigint | sales price |
| on_hand | integer | cached balance |
| reorder_at | integer | low-stock threshold |

`on_hand` is a cache; `stock_movements` is the source of truth.

### sales_orders

`id`, `number` unique, `customer_id` FK, `status`
(`draft|confirmed|fulfilled|closed|cancelled`), `total_cents`, `created_at`.

### invoices

`id`, `number` unique, `customer_id` FK,
`status` (`open|paid|overdue|void`), `amount_cents`, `due_date date`.

### employees

`id`, `name`, `department`, `role`.

### stock_movements

| Column | Type | Notes |
| --- | --- | --- |
| id | bigserial PK | |
| item_id | bigint FK | |
| delta | integer | negative = issue |
| reason | text | "Purchase receipt", "SO-2451", "Adjustment" |
| created_at | timestamptz | |

Adjustment transaction:

```sql
update items set on_hand = greatest(on_hand + $2, 0) where id = $1 returning *;
insert into stock_movements (item_id, delta, reason) values ($1, $2, $3);
-- both in one transaction
```

### attachments

| Column | Type | Notes |
| --- | --- | --- |
| id | bigserial PK | |
| filename | text | sanitized display name |
| content_type | text | e.g. `application/pdf` |
| size_bytes | bigint | upload size |
| object_key | text unique | pointer into S3/MinIO (or disk) |
| uploaded_at | timestamptz | |

File bytes never enter PostgreSQL. Object keys look like
`documents/2026/12/<random>-<filename>`, so a lifecycle policy can expire
orphans by prefix. Downloads are streamed through the app; bucket credentials
stay server-side. The `owner_type`/`owner_id` columns arrive when uploads are
linked to invoices, POs and employees.

## Planned tables by module

```text
Foundation   organizations, users, roles, permissions, role_permissions,
             audit_log, attachments(owner columns), document_sequences,
             currencies, tax_rates

Sales        contacts, price_lists, price_list_items, quotes, quote_lines,
             sales_orders, sales_order_lines, shipments, shipment_lines,
             returns, return_lines

Inventory    categories, warehouses, stock_levels(warehouse_id, item_id),
             stock_transfers, stock_transfer_lines, stock_counts, stock_count_lines,
             lots, lot_movements

Purchasing   requisitions, requisition_lines, purchase_orders,
             purchase_order_lines, goods_receipts, goods_receipt_lines,
             vendor_bills, vendor_bill_lines

Finance      accounts (chart of accounts), journal_entries, journal_lines,
             invoice_lines, payments, payment_allocations, credit_notes,
             tax_returns, periods, bank_accounts, bank_transactions

People       departments, positions, leave_types, leave_requests, leave_balances,
             time_entries, pay_runs, pay_run_lines
```

## Key relationships

- A sales order belongs to one customer and many lines; each line references an
  item and snapshots price and tax at order time.
- Fulfilment creates `stock_movements` and an invoice; deletion is not allowed --
  use credit notes and return receipts.
- Purchase orders snapshot supplier pricing; a goods receipt creates stock
  movements; a vendor bill is matched to PO + receipt before payment.
- Journal lines reference accounts and, when applicable, a source document
  (`sales_order`, `invoice`, `pay_run`). Every entry balances to zero.

## Document numbering

Human numbers are generated per type per year:

```text
document_sequences(type, year, last_value)
  primary key (type, year)
```

`next_number(type)` locks the row, increments, and formats (`SO-2026-0042`).
Sequences are transactional -- a rolled-back order does not consume a number.
The scaffold uses seeded numbers; this table lands with the Finance milestone.

## Indexes

Baseline indexes shipped with the scaffold:

- `sales_orders(customer_id)`, `invoices(customer_id)` -- customer statements
- `stock_movements(item_id)` -- item history / valuation
- `attachments(uploaded_at desc)` -- recent documents
- unique indexes on `customers.code`, `items.sku`, and document numbers

Add as queries appear: `items(name)`, trigram or `tsvector` search for names,
and covering indexes for report queries.

## Migrations

- Forward-only SQL files in `app/internal/store/migrations/`, embedded into the
  binary, applied in filename order at boot.
- Applied versions recorded in `schema_migrations`.
- Wrapped in a transaction per file; serialized with a PostgreSQL advisory lock
  so concurrent replicas cannot double-apply.
- Seed data is separate and idempotent, guarded by the same lock.

Write new migrations as `0002_<name>.sql`; never edit an applied file.
