# 05 | Deployment

The same binary runs in three modes:

| Mode | Store | Command |
| --- | --- | --- |
| Local demo | In-memory, seeded | `go run ./cmd/erp` |
| Local + PostgreSQL | PostgreSQL in Compose | `docker compose up --build` |
| Kubernetes | PostgreSQL (demo) or managed | `kubectl apply -k deploy/k8s` |

## Configuration

| Variable | Default | Purpose |
| --- | --- | --- |
| `ERP_ADDR` | `:8080` | Listen address |
| `DATABASE_URL` | *(empty)* | PostgreSQL DSN; empty = in-memory demo store |
| `ERP_SEED` | `true` | Seed demo data when the database is empty |
| `ERP_DATA_DIR` | `./data` | Upload directory when object storage is not configured |
| `S3_ENDPOINT` | *(empty)* | S3/MinIO endpoint; setting it enables object storage |
| `S3_REGION` | `us-east-1` | Bucket region (MinIO ignores it) |
| `S3_BUCKET` | *(empty)* | Bucket name, e.g. `erp-uploads` |
| `S3_ACCESS_KEY_ID` | *(empty)* | Access key |
| `S3_SECRET_ACCESS_KEY` | *(empty)* | Secret key |
| `S3_USE_PATH_STYLE` | `true` | Path-style addressing; required for MinIO, false for most cloud S3 |

There are no other required settings. Secrets belong in the environment, never
in the image.

## Object storage

Uploads are abstracted behind `blob.Store`:

- **S3/MinIO** when `S3_ENDPOINT` or `S3_BUCKET` is set. The app verifies the
  bucket at boot and creates it if missing (convenient for a fresh MinIO volume).
- **Filesystem** otherwise, writing under `ERP_DATA_DIR`. This keeps
  `go run ./cmd/erp` dependency-free but is single-replica: another pod cannot
  see the files. Use it for local demos only.

Downloads are streamed through the app (`GET /documents/{id}`), so bucket
credentials never reach the browser and no public bucket policy is needed.
Metadata lives in the `attachments` table; bytes live in the bucket.

In production, add a lifecycle rule for the `documents/` prefix to expire
orphaned objects (uploads that never got a metadata row) and enable bucket
versioning where regulations require it.

## Container image

`app/Dockerfile` is a two-stage build:

1. `golang:1.24-alpine` compiles a static binary (`CGO_ENABLED=0`, `-trimpath`,
   `-ldflags="-s -w"`).
2. `alpine:3.21` adds CA certificates and a non-root user (uid 10001), then
   copies only the binary.

Templates, CSS and htmx are embedded, so there is nothing else to copy. The
image runs as non-root and needs no writable filesystem.

```bash
docker build -t meridian/erp:dev app
docker run --rm -p 8080:8080 -e DATABASE_URL=... meridian/erp:dev
```

Health endpoints:

- `GET /healthz` -- process is up (liveness)
- `GET /readyz` -- database reachable (readiness)

## Docker Compose

`app/docker-compose.yml` starts PostgreSQL 17, MinIO and the app, gated on
health checks:

- **app** -- <http://localhost:8080>
- **MinIO console** -- <http://localhost:9001> (`erp` / `erp-secret`), bucket
  `erp-uploads`
- **PostgreSQL** -- `localhost:5432` (`erp` / `erp`)

A one-shot `minio-init` container creates the bucket; the app also creates it if
missing. Migrations and seeding run automatically on boot.

```bash
cd app
docker compose up --build -d
open http://localhost:8080
docker compose logs -f app
docker compose down          # keep data (Postgres + MinIO volumes)
docker compose down -v       # wipe both volumes
```

Uploads from the Documents page appear in the MinIO console under
`erp-uploads/documents/...`.

## Kubernetes

Manifests live in `app/deploy/k8s/` and are plain YAML assembled with Kustomize:

| File | Contents |
| --- | --- |
| `namespace.yaml` | `erp` namespace |
| `configmap.yaml` | `ERP_ADDR`, `ERP_SEED` |
| `secret.yaml` | `DATABASE_URL` (demo credentials -- replace) |
| `postgres.yaml` | Single-instance StatefulSet + headless Service + 5Gi PVC |
| `app.yaml` | 2-replica Deployment + Service, probes, hardened security context |
| `hpa.yaml` | CPU-based autoscaling, 2-6 replicas |
| `ingress.yaml` | nginx ingress, TLS host placeholder |

```bash
# build and push to your registry first
docker build -t registry.example.com/meridian/erp:1.0.0 app
docker push registry.example.com/meridian/erp:1.0.0
# update the image in app/deploy/k8s/app.yaml, then:
kubectl apply -k app/deploy/k8s
kubectl -n erp get pods,svc,ingress
kubectl -n erp rollout status deploy/erp
```

Production notes:

- Replace the demo PostgreSQL with a managed service and update `DATABASE_URL`.
  Keep `postgres.yaml` for local clusters only.
- Set the `S3_*` variables in the secret to use real object storage. Without
  them, uploads go to the `/data` emptyDir and vanish with the pod -- fine for a
  demo, not for production. Point the bucket at S3/R2/GCS-S3 and leave
  `S3_USE_PATH_STYLE=false` unless the provider requires path-style.
- Put credentials in External Secrets / Sealed Secrets, not in git.
- Set `ERP_SEED=false` in production.
- Point the ingress at a real host and certificate issuer (cert-manager).
- Migrations run at boot and are serialized with an advisory lock, so rolling
  updates with two replicas are safe. Always take a backup before a release that
  adds migrations.
- The deployment is stateless: scale replicas or restart freely. Sessions, when
  added, must live in PostgreSQL or Redis rather than process memory. Uploads
  require a shared object store, not the per-pod emptyDir.

### Rolling updates and rollback

```bash
kubectl -n erp set image deploy/erp erp=registry.example.com/meridian/erp:1.1.0
kubectl -n erp rollout status deploy/erp
kubectl -n erp rollout undo deploy/erp   # if needed
```

Readiness probes keep traffic off new pods until `/readyz` passes. Since the app
serves no in-process state, old and new pods can run side by side.

## Backups

- PostgreSQL: nightly `pg_dump` plus continuous WAL archiving for point-in-time
  recovery. Test restores quarterly.
- Object storage: enable versioning/lifecycle rules and back up the uploads
  bucket with the database backup set. Metadata and bytes must be restored
  together or attachment rows will point at missing objects.
- PVC snapshots are a convenience, not a backup strategy on their own.
- Configuration lives in git; secrets are backed up in the secret manager.

## Observability

Today: structured `slog` logs (method, path, duration) and health probes.
Next: Prometheus metrics (`http_requests_total`, latency histogram, DB pool
stats), OpenTelemetry traces, and alerts on error rate, p95 latency, probe
failures and replication lag.

## Local development

```bash
cd app
go run ./cmd/erp                    # in-memory DB, uploads to ./data
go test ./...                       # store, blob + handler tests
make compose-up                     # Postgres + MinIO
```

The in-memory store exercises the same handlers and templates as PostgreSQL, so
UI work does not require a database. The filesystem blob store does the same for
uploads; use Compose when you need to test the S3/MinIO path. Anything touching
SQL needs the Compose stack (or any reachable PostgreSQL).
