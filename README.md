# Meridian ERP

A simple, complete design for a full ERP suite — plus a clickable mockup and a
runnable scaffold.

Built with **Go**, **htmx**, **PostgreSQL** and **S3/MinIO** for uploads,
packaged with **Docker** and **Kubernetes**.

| Deliverable | Where | What it is |
| --- | --- | --- |
| Design | [`docs/`](docs/) | Architecture, modules, data model, roadmap, deployment |
| Mockup | [`mockup/index.html`](mockup/index.html) | Standalone clickable UI — open it in a browser |
| Scaffold | [`app/`](app/) | Working Go + htmx + PostgreSQL app, containerized |

## Screenshots

| Dashboard | Sales | Inventory |
| --- | --- | --- |
| ![Dashboard](docs/screenshots/dashboard.png) | ![Sales](docs/screenshots/sales.png) | ![Inventory](docs/screenshots/inventory.png) |

| Purchasing | Finance | People | Documents |
| --- | --- | --- | --- |
| ![Purchasing](docs/screenshots/purchasing.png) | ![Finance](docs/screenshots/finance.png) | ![People](docs/screenshots/people.png) | ![Documents](docs/screenshots/documents.png) |

## The suite at a glance

```text
Foundation · Sales · Inventory · Purchasing · Finance · People · Reporting
```

- **Sales** — customers, quotes, orders, fulfilment, invoices
- **Inventory** — items, warehouses, stock ledger, counts, reorder points
- **Purchasing** — suppliers, requisitions, purchase orders, goods receipts
- **Finance** — AR/AP, double-entry ledger, payments, statements, reports
- **People** — directory, leave, timesheets, payroll export
- **Reporting** — cross-module dashboards, saved views, exports
- **Documents** — uploads stored in S3/MinIO, metadata in PostgreSQL

The scaffold implements the vertical slice end to end: dashboard, customer
create/search, sales orders, live stock adjustments with a movement ledger,
suppliers, invoices, the employee directory, and a document store with uploads
to S3/MinIO (filesystem fallback for no-Docker runs).

## Try it

### 1. Clickable mockup (no install)

```bash
xdg-open mockup/index.html   # or just double-click the file
```

Every nav item works: dashboard, sales, inventory (stock buttons update live),
purchasing, finance, people and reports. "New customer" opens a dialog and adds
a row.

### 2. Run the app (no database)

```bash
cd app
go run ./cmd/erp
# → http://localhost:8080
```

Uses an in-memory store seeded with demo data. Same handlers and templates as
the PostgreSQL build. Uploads are written to `app/data/` (filesystem blob store)
unless `S3_*` is configured.

### 3. Run with PostgreSQL + MinIO (Docker Compose)

```bash
cd app
docker compose up --build -d
# → http://localhost:8080        (app)
# → http://localhost:9001        (MinIO console: erp / erp-secret)
```

Migrations, seed data and the `erp-uploads` bucket are created automatically.
Uploads land in MinIO; metadata stays in PostgreSQL.

### 4. Deploy to Kubernetes

```bash
docker build -t meridian/erp:dev app        # push to your registry first
kubectl apply -k app/deploy/k8s             # namespace, Postgres, app, HPA, ingress
kubectl -n erp get pods,svc,ingress
```

Includes probes (`/healthz`, `/readyz`), a hardened security context, two
replicas and CPU-based autoscaling. See
[deployment docs](docs/05-deployment.md) for production notes.

## Project layout

```text
erp/
├── docs/
│   ├── 01-architecture.md    modular monolith, request flow, scaling
│   ├── 02-modules.md         module scope, cross-module flows, build order
│   ├── 03-data-model.md      ERD, tables, conventions, migrations
│   ├── 04-roadmap.md         phases, MVP cut line, risks
│   └── 05-deployment.md      config, Docker, Kubernetes, backups
├── mockup/
│   └── index.html            self-contained clickable UI
└── app/
    ├── cmd/erp/main.go       config → store → web → graceful shutdown
    ├── internal/
    │   ├── config/           environment configuration
    │   ├── domain/           entities, money conventions
    │   ├── blob/             S3/MinIO + filesystem object storage
    │   ├── store/            Store interface, Memory + Postgres, migrations
    │   └── web/              router, handlers, templates, static assets
    ├── deploy/k8s/           Kustomize manifests
    ├── Dockerfile            multi-stage, non-root runtime
    ├── docker-compose.yml    app + PostgreSQL 17
    └── Makefile              run, test, build, compose targets
```

## How it works

- **Server-rendered HTML + htmx.** Search boxes, create-customer and stock
  adjustment work as partial updates; no SPA, no JSON API to maintain.
- **Modular monolith.** One binary, one database, module seams that can be
  extracted later if a real constraint appears.
- **Two stores, one interface.** `store.Memory` for demos and tests,
  `store.Postgres` for production. Handlers don't know the difference.
- **Money in cents.** `bigint` minor units everywhere; formatting in the view.
- **Append-only ledgers.** Stock changes write a movement row and update the
  cached balance in the same transaction.
- **Uploads live outside the database.** File bytes go to S3/MinIO (or disk in
  local runs); PostgreSQL stores only attachment metadata and object keys.
- **Migrations in the binary.** Embedded SQL, applied at boot, serialized with
  an advisory lock so replicas can't race.

## Develop

```bash
cd app
go test ./...          # unit + handler tests
go vet ./...
make compose-up        # PostgreSQL-backed, rebuilt
make compose-down
```

## Design decisions worth knowing

| Decision | Reason |
| --- | --- |
| htmx over React/SPA | CRUD-heavy ERP, small team, no build chain or state sync |
| PostgreSQL over NoSQL | Transactions, constraints, ledgers, reporting |
| Modular monolith over microservices | One deployable until a module truly needs its own scale |
| In-memory store | Instant demos and fast tests without Docker |
| S3/MinIO for uploads | Keeps the database small; the same API works locally and in the cloud |
| Plain SQL + `pgx` | Explicit queries, easy to review and index |

## Next steps

The roadmap ([docs/04-roadmap.md](docs/04-roadmap.md)) sequences the work:
foundation (auth, tenancy, RBAC, audit) → inventory ledger → sales →
finance → purchasing → people → reporting. The fastest useful MVP is:

> log in → create an item → receive stock → quote/order → ship → invoice →
> see revenue and stock on the dashboard.
