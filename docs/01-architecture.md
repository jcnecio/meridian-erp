# 01 | Architecture

Meridian is designed as a **modular monolith**: one Go binary, one PostgreSQL
database, clear internal boundaries. ERP workloads are dominated by transactional
CRUD, reporting and integration -- this shape is cheaper to build, run and reason
about than a fleet of microservices, while keeping module seams clean enough to
extract services later if a real constraint appears.

## Goals

| Goal | Consequence |
| --- | --- |
| Fast to build and operate | Single artifact, no SPA build chain, no service mesh |
| Correct under concurrency | Money in minor units, DB transactions, immutable ledgers |
| Easy to extend per module | Vertical slices; modules own their tables and handlers |
| Deployable anywhere | Container image + plain Kubernetes manifests |
| Understandable by a small team | ~10k lines of Go, no ORM, no codegen required |

Non-goals for v1: multi-region active-active, event sourcing, per-tenant
databases, plugin SDK.

## System shape

```text
                        +--------------------------------------------+
   Browser              |               Go binary (erp)              |
+----------+  HTML/htmx  |  +--------+   +----------+   +--------+    |
|  htmx    |<---------- to |  |  web   |- to | domain / |- to | store  |    |
| templates|             |  |handlers|   | services |   |interface|   |
+----------+             |  +---+----+   +----------+   +---+----+    |
                          |      | blob.Store               | pgx     |
                          |      v                          v         |
                          +------+--------------------------+---------+
                                 |                          |
                    +------------v----------+    +----------v---------+
                    | S3 / MinIO (uploads)  |    |     PostgreSQL     |
                    | file bytes            |    | schema + ledgers   |
                    +-----------------------+    +--------------------+
```

- **Server-rendered UI.** Every page is HTML produced by `html/template`. htmx
  upgrades forms, search boxes and inline actions into partial updates. No JSON
  API is needed for the browser; integrations can get one later.
- **One deployable.** Templates, CSS and htmx are `go:embed`-ed, so the binary
  is self-contained. Static assets are served from memory.
- **Store boundary.** Handlers depend on `store.Store`. Production uses
  `store.Postgres`; development and tests use `store.Memory` with seeded data.
  No handler imports a database driver directly.
- **Object storage boundary.** Uploads go through `blob.Store`: S3/MinIO in
  Compose and production, a local directory for dependency-free runs. The
  browser never talks to MinIO directly -- downloads are streamed through the
  app, so bucket credentials stay server-side.
- **PostgreSQL is the system of record.** Money, stock and documents live in
  relational tables with constraints. Reporting reads the same database.

## Request flow

1. `net/http` (Go 1.22 method patterns) routes `GET /inventory` to a handler.
2. The handler calls `store.ListItems(ctx, query)`.
3. The store runs parameterised SQL through `pgx` and returns domain structs.
4. The handler renders `layouts + page` into a buffer and writes HTML.
5. For htmx requests (`POST /inventory/adjust`) the handler returns only the
   table partial plus an out-of-band toast fragment.

Errors are logged with `log/slog`; 5xx returns a generic message. There is no
global mutable state beyond the store and template cache.

## Module boundaries

```text
cmd/erp          process wiring: config to store to web to graceful shutdown
internal/config  environment configuration
internal/domain  shared entities and money conventions
internal/store   persistence interface, Postgres + Memory implementations,
                 embedded SQL migrations
internal/web     router, handlers, templates, static assets
deploy/k8s       namespace, PostgreSQL, app, HPA, ingress
```

Inside `internal/store`, each module's queries live in its own file as the suite
grows (`sales.go`, `inventory.go`, `finance.go`). Handlers follow the same
pattern. A module may read another module's data through the store interface,
but writes that cross modules should go through a service function that owns the
transaction (e.g. goods receipt writes stock **and** a PO status change).

## Data conventions

- **Money**: `bigint` minor units (cents). Never float. Display formatting lives
  in the view layer.
- **Time**: `timestamptz` in UTC; render in the user's timezone.
- **Identity**: `bigserial` internal IDs; human-readable document numbers
  (`SO-2454`, `INV-8803`) generated per document type.
- **Ledgers**: stock movements and journal entries are append-only. Balances are
  either derived or updated in the same transaction as the ledger row.
- **Deletes**: master data is deactivated (`active` flag) rather than deleted;
  documents are voided, not removed.
- **Audit**: `created_at` / `updated_at` plus an `audit_log` table in later
  milestones.

## Concurrency & consistency

- Stock adjustments: one transaction; `update items ... returning` then insert the
  movement, so the ledger and balance cannot diverge.
- Document numbering: a per-type sequence inside the same transaction as the
  insert (planned; the scaffold uses readable seed numbers).
- Migrations: applied at boot, recorded in `schema_migrations`, serialized with
  a PostgreSQL advisory lock so replicas cannot race.
- Demo seeding: same advisory-lock pattern, idempotent by design.

## Security model (v1 to later)

Planned layers, in order:

1. **Session auth** -- signed HTTP-only cookie, argon2id password hashes.
2. **RBAC** -- roles map to permissions (`sales.order.create`,
   `finance.invoice.approve`, ...); handlers check permissions, templates hide
   actions.
3. **CSRF** -- token in forms and `hx-headers`.
4. **Tenancy** -- `org_id` on every business table; scope every query. Row-level
   security is the backstop once the schema stabilises.
5. **Audit** -- who changed what, with before/after diffs for sensitive records.

The scaffold intentionally ships none of this yet so the domain stays readable;
the schema and handler seams are ready for it.

## Technology choices

| Choice | Why |
| --- | --- |
| Go + `net/http` | One binary, fast start, tiny memory, strong stdlib routing |
| `html/template` | Context-aware escaping, zero build step, easy for teams |
| htmx | Server-driven interactivity without a SPA or a JSON API |
| PostgreSQL + `pgx` | Transactions, constraints, reporting, window functions |
| S3 + AWS SDK v2 | Object storage; MinIO locally, real S3 in production |
| Plain SQL migrations + `embed` | No extra tooling; migrations ship inside the binary |
| Alpine container | ~15 MB runtime, non-root, health-check friendly |

Measured baseline: the scaffold serves every page in < 5 ms locally with a
single-digit MB RSS footprint.

## Scaling path

1. **Vertical first.** PostgreSQL and a 2-replica Deployment go far.
2. **Read replicas** for reporting; keep writes on the primary.
3. **Background workers** for exports, emails and integrations -- same binary,
   `erp worker` subcommand.
4. **Cache** hot reference data (items, price lists) with short TTLs.
5. **Extract a service** only when a module has a genuinely different scaling or
   ownership profile (e.g. document rendering or search).

Deployment details live in [05-deployment.md](05-deployment.md).
