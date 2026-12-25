# 04 | Roadmap

Indicative plan for a small team (2-3 engineers). Durations are working weeks,
not calendar promises; they shrink or grow with how much you borrow versus build.

## Phase 0 -- Scaffold (done)

- [x] Design docs, clickable mockup, Go + htmx + PostgreSQL scaffold
- [x] In-memory demo store and seeded PostgreSQL store
- [x] Customers, items, stock adjustments, orders, invoices, directory
- [x] Document uploads: S3/MinIO locally, filesystem fallback, metadata in PostgreSQL
- [x] Embedded migrations, health/readiness probes, graceful shutdown
- [x] Docker image, Compose stack (PostgreSQL + MinIO), Kubernetes manifests

Acceptance: `go test ./...` and `go run ./cmd/erp` work with no database;
`docker compose up` serves the same app against PostgreSQL.

## Phase 1 -- Foundation (~=3 weeks)

- Users, sessions, argon2id passwords, login/logout
- Organizations and `org_id` scoping on all business tables
- Roles and permissions; handler middleware + template helpers
- CSRF protection for forms and htmx
- Document sequences; audit log for sensitive changes
- Attachments linked to records (invoice PDFs, PO receipts, employee files)
- Settings: company profile, currencies, tax rates, units

Acceptance: two roles see different actions; every write is attributable and
tenant-scoped; no endpoint works without a session except health checks.

## Phase 2 -- Inventory ledger (~=4 weeks)

- Warehouses and per-warehouse stock levels
- Stock transfers, counts and adjustments with reason codes
- Item categories, units, cost and valuation (weighted average first)
- Reorder suggestions and approval to purchase requisition
- Ledger-backed on-hand; rebuild/audit command `erp stock rebuild`

Acceptance: balance always equals the sum of movements; concurrent adjustments
never lose updates; counts post adjustment movements.

## Phase 3 -- Sales order-to-cash (~=5 weeks)

- Quotes with lines, discounts and tax snapshots
- Sales orders and status workflow
- Pick/pack/ship; shipment posts stock movements
- Invoice generation from orders; credit notes and returns
- Customer statements, order history, price lists

Acceptance: a quote can be converted to an order, shipped, invoiced and paid
without manual data entry; stock and AR reconcile.

## Phase 4 -- Finance (~=6 weeks)

- Chart of accounts and double-entry journal
- Posting rules for sales, purchases, stock and payroll
- AR: payments, allocations, aging; AP: vendor bills, payment runs
- Three-way match (PO to receipt to bill)
- Bank accounts and statement import
- Trial balance, P&L, balance sheet, cash flow; period close and lock

Acceptance: every document posts balanced entries; statements reconcile to the
ledger; closing a period blocks back-dated postings.

## Phase 5 -- Purchasing (~=4 weeks)

- Requisitions and approval thresholds
- Purchase orders with price snapshots and expected dates
- Goods receipts (partial and over-receipt rules)
- Vendor bill matching and supplier scorecards
- Suggested POs from reorder points

Acceptance: procured stock arrives through receipts, bills match within
tolerance, and AP payments close the loop.

## Phase 6 -- People (~=4 weeks)

- Employee records, departments, positions, org chart
- Leave types, balances, requests and approvals
- Timesheets and approvals
- Payroll export and journal hand-off

Acceptance: a leave request changes balances and appears in the calendar;
payroll export balances to the GL.

## Phase 7 -- Reporting, API & integrations (~=4 weeks)

- Saved report views, filters, CSV export
- Scheduled reports (email) via a worker subcommand
- Read-only JSON API for selected resources
- Webhooks and bank/payment integrations
- Dashboard widgets per role

Acceptance: an external tool can read orders and stock with a token; a weekly
report arrives by email.

## Phase 8 -- Hardening (continuous)

- Backups, PITR and restore drills
- Load tests on hot paths (order entry, stock adjust, invoice list)
- Metrics (Prometheus), tracing and structured logs
- Security review: OWASP ASVS basics, dependency scanning
- Accessibility pass on the UI

## MVP cut line

If you need value fastest, ship **Phase 1 + 2 + 3 + basic AR invoicing**:

> log in to create item to receive/adjust stock to quote/order to ship to invoice  to 
> see revenue and stock on a dashboard.

That is a usable light ERP for a small distributor. Finance proper, purchasing
workflow and HR can follow.

## Non-goals (for now)

- Manufacturing/MRP, BOMs and production routing
- Multi-entity consolidation and multi-currency revaluation (model is ready;
  implementation is later)
- Full CRM, marketing automation, e-commerce storefront
- Mobile apps -- the responsive web UI is the mobile experience
- Microservices, event streaming, CQRS

## Risks

| Risk | Mitigation |
| --- | --- |
| Scope creep across modules | Vertical slices; each phase has an acceptance test |
| Ledger drift (stock/GL) | Append-only ledgers, one write path, rebuild commands |
| Slow reports as data grows | SQL views, indexes, read replica for reporting |
| Migration mistakes in production | Transactions, advisory lock, backups, tested restores |
| Small-team bus factor | Keep the stack boring; document decisions in this folder |

## Definition of done (per slice)

- Schema migration + store implementation (Postgres and Memory)
- Handler, templates, htmx behaviour, empty/error states
- Tests for the business rules and a handler smoke test
- Seed/demo data and a mockup update where relevant
- Docs updated; probes still green
