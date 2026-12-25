# 02 | Modules

The suite is organized as vertical modules that share one database and one UI
shell. Each module owns its tables, its handlers and its screens; cross-module
effects go through explicit service calls.

```text
+---------------------------- Meridian ERP ----------------------------+
|  Foundation: identity | org | permissions | numbering | audit        |
+----------+-----------+------------+-----------+----------+-----------+
|  Sales   | Inventory | Purchasing |  Finance  |  People  | Reporting |
|  quotes  | items     | suppliers  | AR / AP   | directory| saved     |
|  orders  | stock     | POs        | GL / tax  | leave    | views     |
|  prices  | counts    | receipts   | payments  | payroll  | exports   |
+----------+-----------+------------+-----------+----------+-----------+
```

## Foundation

Shared capabilities every module leans on. Build this first; it is the difference
between a demo and a system.

- Organizations and users, roles and permissions
- Document numbering per type and year (`SO-2026-0001`)
- Audit log and change history
- File attachments -- a general document store today; links to invoices, POs and
  employees arrive with those modules
- Notifications and a simple activity feed
- Currency, tax rate and unit-of-measure reference data

**In the scaffold:** a single implicit organization, readable document numbers,
timestamps, and a documents page with uploads stored in S3/MinIO (filesystem
fallback). Auth, RBAC and audit are the first milestone after the demo.

## Sales (order-to-cash)

Purpose: turn demand into shipped goods and invoices.

Core entities: `customers`, `contacts`, `price_lists`, `quotes`,
`quote_lines`, `sales_orders`, `sales_order_lines`, `shipments`.

MVP:

- Customer directory with search and open balance
- Quotes to sales orders with line items, discounts and tax
- Order statuses: draft to confirmed to fulfilled to closed
- Fulfilment creates stock movements and an invoice
- Customer statement and order history

Later: sales reps and commissions, returns/RMA, subscriptions, CRM pipeline.

**In the scaffold:** customers (create + search), sales orders (list),
dashboard rollups.

## Inventory (stock)

Purpose: know what you have, where it is, and why it changed.

Core entities: `items`, `categories`, `warehouses`, `stock_movements`,
`stock_transfers`, `stock_counts`, `lots` (later).

MVP:

- Item master: SKU, unit, price, reorder point
- Stock ledger -- every change is an immutable movement row
- Adjustments with a reason code, transfers between warehouses
- Low-stock view and reorder suggestions
- Valuation at cost (FIFO/average in a later milestone)

Design rule: `on_hand` is a cache of the ledger. Updates to both happen in one
transaction; the ledger wins in any dispute.

**In the scaffold:** items, live stock adjustment (htmx), movement history,
low-stock badges.

## Purchasing (procure-to-pay)

Purpose: get the right goods at the right price, and pay correctly.

Core entities: `suppliers`, `requisitions`, `purchase_orders`,
`purchase_order_lines`, `goods_receipts`, `vendor_bills`.

MVP:

- Supplier directory and terms (lead time, currency, payment terms)
- Requisition to approval to purchase order
- Goods receipt updates stock and PO status
- Three-way match: PO to receipt to vendor bill
- Suggested POs from reorder points

Later: blanket orders, price agreements, supplier scorecards, landed cost.

**In the scaffold:** supplier directory, data model, UI placeholders for the
approval/receipt flow.

## Finance (record-to-report)

Purpose: a trustworthy ledger and the reports that come from it.

Core entities: `invoices`, `invoice_lines`, `payments`, `journal_entries`,
`journal_lines`, `accounts`, `tax_rates`, `periods`.

MVP:

- AR: invoices, payments, credit notes, aging
- AP: vendor bills, payment runs, three-way match
- General ledger with balanced double-entry postings
- Tax handling (rate per line, jurisdiction later)
- Reports: trial balance, P&L, balance sheet, cash position
- Period close and locking

Rules: every posting is balanced (Sum debits = Sum credits); documents are voided,
never deleted; money is integer minor units.

**In the scaffold:** invoice list, receivables rollups, aging summary in the
mockup, no GL yet.

## People (hire-to-retire)

Purpose: the employee record and the HR workflows around it.

Core entities: `employees`, `departments`, `positions`, `leave_requests`,
`time_entries`, `pay_runs`.

MVP:

- Employee directory and org chart
- Leave requests with balances and approvals
- Time tracking and timesheets
- Payroll export (CSV) that hands a journal to Finance

Later: recruiting, onboarding checklists, performance reviews, benefits.

**In the scaffold:** employee directory, an attendance sheet per pay period (days worked/scheduled), and a PH payroll slice (SSS/PhilHealth/Pag-IBIG/BIR withholding, draft/finalize, CSV export).

## Reporting

Purpose: one place to answer "how are we doing?" without exporting to Excel.

- Cross-module dashboards (revenue, margin, stock, cash)
- Saved views with filters, shared per role
- CSV export first; PDF and scheduled email later
- Report definitions stay in SQL views so they are testable

**In the scaffold:** dashboard rollups; the mockup shows the target report pages.

## Admin & integrations

- Company settings, currencies, tax rates, numbering
- Users, roles and permissions
- Integrations: bank feeds, payment providers, e-commerce, accounting exports
- Webhooks and a read-only JSON API (same handlers, content negotiation)

## Cross-module flows

| Flow | Steps |
| --- | --- |
| Order-to-cash | Quote to SO to pick/pack to ship (stock v) to invoice (AR ^) to payment (cash ^) to GL |
| Procure-to-pay | Requisition to PO to receipt (stock ^) to vendor bill to 3-way match to payment to GL |
| Record-to-report | Journal entries to trial balance to P&L / balance sheet to period close |
| Hire-to-retire | Employee to time/leave to payroll run to journal to GL |

## Build order

Foundation to Inventory to Sales to Purchasing to Finance to People to Reporting.
Inventory and Sales come first because they exercise the ledgers and numbering
that Finance later depends on.
