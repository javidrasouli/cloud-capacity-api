# cloud-capacity-api

HTTP API for selling cloud capacity. It reports what a customer can buy, atomically reserves every resource a product needs, holds that reservation until it expires, then commits, provisions, and releases it.

A reservation is one customer, one product, and a quantity. The product recipe is frozen onto the allocation, and every pool counter, contract quota, and sales limit moves in the same database transaction.

## Quick start

```bash
docker compose up --build
curl http://127.0.0.1:8080/healthz
curl "http://127.0.0.1:8080/v1/capacity?customer_id=cust-nova&region_id=thr-1&lang=en"
```

`SEED=true` loads the demo catalog only when the database has no regions. Postgres data lives in the `capacity-data` volume. Reset it with:

```bash
docker compose down -v
```

Grafana is at [http://127.0.0.1:3000](http://127.0.0.1:3000). The Cloud capacity dashboard shows HTTP traffic, allocation and provision outcomes, and logs. A `trace_id` on a log line opens the matching trace. Prometheus is at [http://127.0.0.1:9090](http://127.0.0.1:9090). The API sends OTLP only when `OTEL_EXPORTER_OTLP_ENDPOINT` is set; Compose sets it to the collector.

## Demo catalog

| Customer | Regions on the contract | Notable limits |
| --- | --- | --- |
| `cust-acme` | `thr-1`, `tbz-1` | GPU quota 8, `vm.gpu.thr` product quota 20 |
| `cust-nova` | `thr-1` | GPU quota 1, `vm.small.thr` product quota 5 |

Products include `vm.small`, `vm.large`, `vm.gpu`, `dbaas.pg.small`, and `volume.ssd` in Tehran (`thr-1`). Tabriz (`tbz-1`) has `vm.small`. `vm.gpu` has a sales cap of 4 and a 2-minute hold. Other VMs hold for 15 minutes.

Resource amounts are integers:

| Kind | Unit | Supply |
| --- | --- | --- |
| `cpu` | millicores | divisible |
| `ram` | MiB | divisible |
| `storage` | GiB | divisible |
| `gpu` | devices | discrete |
| `public_ip` | addresses | discrete |
| `managed_postgres` | instances | discrete |
| `managed_kubernetes` | instances | discrete |

## Walkthrough

Reserve one small VM, then commit it. Mutations require `Idempotency-Key`. Add `?lang=en` for English error text. The default error language is Persian.

```bash
curl -s -D - -X POST http://127.0.0.1:8080/v1/allocations \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: reserve-1' \
  -d '{
    "customer_id": "cust-nova",
    "product_id": "vm.small.thr",
    "quantity": 1,
    "client_request_id": "req-1"
  }'
```

A new hold returns `201`. Replaying the same key and body returns `200` and `Idempotent-Replayed: true`.

```bash
curl -s -X POST http://127.0.0.1:8080/v1/allocations/<id>/commit \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: commit-1' \
  -d '{"customer_id":"cust-nova"}'
```

The provision worker then moves `committed` to `allocated` without changing pool counters. Cancel and release use the same body and header on `/cancel` and `/release`.

## Lifecycle

```text
request → held → committed → allocated → released
            ├→ cancelled
            └→ expired
```

| Status | Pool counter |
| --- | --- |
| `held` | `reserved` |
| `committed`, `allocated` | `allocated` |
| `cancelled`, `expired`, `released` | freed |

Commit reserves a wallet charge **outside** the database transaction (`POST /v1/wallet/reservations` with the allocation id), then moves `reserved` to `allocated` and sets status `committed`. After that attempt finishes, the API publishes one JSON message on the Redis channel `wallet:allocation-results`: `{"allocation_id","outcome"}` where outcome is `committed` or `rolled_back`. The wallet subscribes to that channel. A lost `committed` message is published again when the same commit is replayed and the allocation is still `committed` or `allocated`. Empty `REDIS_URL` publishes nothing. The wallet declines with no message. The provision worker only changes status. Reconciliation releases capacity only after the resource service reports a definitive `not_found`. No outbound HTTP call runs inside a database transaction.

Lock order inside a reservation: idempotency key, allocation, customer, pools (by kind), product sales.

## API

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/healthz` | Process is up |
| `GET` | `/readyz` | Process is accepting traffic and Postgres answers |
| `GET` | `/v1/capacity` | Sellable products for a customer |
| `POST` | `/v1/allocations` | Create a hold |
| `GET` | `/v1/allocations/{id}` | Read one allocation |
| `GET` | `/v1/allocations/{id}/events` | Audit events |
| `POST` | `/v1/allocations/{id}/commit` | Finalize a hold |
| `POST` | `/v1/allocations/{id}/cancel` | Drop a hold |
| `POST` | `/v1/allocations/{id}/release` | Return committed or allocated capacity |
| `POST` | `/internal/allocations/{id}/release` | Same release for `X-Actor: wallet` or `resource-service`, including a still-committed allocation |
| `GET` | `/v1/customers/{id}/allocations` | List a customer's allocations |
| `GET` | `/v1/customers/{id}/client-requests/{clientRequestId}` | Recover a reservation by client id |

Capacity query parameters: `customer_id`, `region_id`, `product_id`, `limit` (default 50, max 200), `cursor`. Allocation lists also accept `status`.

Admin routes live under `/v1/admin`: regions, pools, products, customers, and `PUT /v1/admin/customers/{id}/contract`. `POST /v1/admin/sweep` expires due holds.

Business failures return `{"code": <int>, "error": "<message>"}`. `409` means a conflict such as insufficient pool capacity. `422` means a contract, quota, sales-limit, or wallet refusal.

## Configuration

Copy `.env.example` to `.env`. `DATABASE_URL` is required. Empty `WALLET_SERVICE_URL` and `RESOURCE_SERVICE_URL` select in-process stubs that approve every check. Empty `REDIS_URL` publishes nothing.

| Variable | Default | Meaning |
| --- | --- | --- |
| `HTTP_ADDR` | `:8080` | Listen address |
| `SEED` | `true` | Load the demo catalog into an empty database |
| `LOG_LEVEL` | `INFO` | `DEBUG`, `INFO`, `WARN`, `ERROR` |
| `LOG_FORMAT` | `json` | `json` or `console` |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | empty | OTLP/HTTP base URL. Empty keeps logs on stdout and exports nothing |
| `REDIS_URL` | empty | Redis URL for the wallet commit pub/sub channel. Empty publishes nothing |
| `SWEEP_INTERVAL` | `1s` | How often expired holds are released |
| `IDEMPOTENCY_TTL` | `24h` | How long a key replays its stored response |
| `PROVISION_LEASE_DURATION` | `60s` | Must be longer than `PROVISION_TIMEOUT` |
| `RECONCILIATION_DAILY_TIME` | `00:00` | UTC `HH:MM` for the daily pass |
| `RECONCILIATION_INTERVAL` | `0` | Extra interval between passes. Compose sets `1m` |

## Local development

Requires Go 1.27.4 and Postgres 16.

```bash
cp .env.example .env
docker compose up postgres -d
export DATABASE_URL=postgres://capacity:capacity@127.0.0.1:5432/capacity?sslmode=disable
docker compose run --rm migrate
go run ./cmd/server
```

```bash
make test
make build
```

Migrations are applied with [golang-migrate](https://github.com/golang-migrate/migrate) through `scripts/migrate.sh`. The script refuses to run `up` over an unversioned schema. `scripts/migrate.sh baseline` stamps a legacy database after comparing it with a clean database at version `20261126000100`.

## Layout

```text
cmd/server                     process entrypoint
internal/bootstrap             wiring, HTTP server, seed, shutdown
internal/worker                hold sweep, provision, reconcile
internal/usecase               reserve, lifecycle, queries, admin
internal/model                 domain types and catalogued errors
internal/capacity              sellable-capacity policy
internal/ports                 repository and usecase interfaces
internal/repository/postgres   GORM persistence
internal/delivery/http         Gin handlers, DTOs, middleware
internal/integration/httpdep   wallet and provisioner HTTP client
internal/integration/redis     wallet outcome pub/sub
internal/telemetry             OTLP traces, metrics, and log export
pkg/seed                       demo catalog
deploy/observability           collector, Prometheus, Tempo, Loki, Grafana
pkg/idgen                      id generation
migrations                     SQL migrations
```

## Out of scope

Authentication, real billing, real VM creation, a UI, and a distributed saga or outbox.
