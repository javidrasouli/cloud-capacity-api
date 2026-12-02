# Request paths

Customer mutations require `Idempotency-Key`. Business errors default to Persian. `?lang=en` returns English text. `409` is a capacity conflict. `422` is a contract, quota, sales-limit, or wallet refusal.

## Reserve

`POST /v1/allocations` creates a hold. A new hold returns `201`. Replaying the same key and body returns `200` and `Idempotent-Replayed: true`.

```mermaid
sequenceDiagram
  participant Client
  participant API
  participant DB

  Client->>API: POST /v1/allocations
  API->>DB: lock key, customer, pools, sales
  alt capacity accepted
    DB-->>API: status held
    API-->>Client: 201 hold
  else quota, pool, or contract refusal
    DB-->>API: refusal stored
    API-->>Client: 409 or 422
  end
```

Lock order: idempotency key, allocation, customer, pools by resource kind, then product sales.

## Commit

`POST /v1/allocations/{id}/commit` reserves a wallet charge and moves the hold to `committed`. Resource provisioning is not awaited.

```mermaid
sequenceDiagram
  participant Client
  participant API
  participant Wallet
  participant DB
  participant Worker

  Client->>API: POST commit
  API->>DB: read hold and increment attempt
  API->>Wallet: POST /v1/wallet/reservations
  alt wallet declines or is down
    API-->>Client: 422 or 503
  else reservation accepted
    API->>DB: move reserved to allocated and insert committed notice
    API-->>Client: 200 committed
    Worker->>DB: due wallet notice
    Worker->>Wallet: POST /v1/wallet/reservations/outcome
    Worker->>DB: mark delivered
  end
```

If the reservation is accepted and the commit transaction does not stay committed, a following short transaction writes a `rolled_back` row. Delivery waits about 30 seconds so a fast retry can replace that row with `committed`. The wallet settles or releases only the open reservation with the same `allocation_id` and `attempt`. A new reserve for that allocation replaces the previous open reservation.

Cancel and hold expiry do not call the wallet, because no reservation exists yet.

## Cancel and expiry

`POST /v1/allocations/{id}/cancel` cancels an open hold and returns its reserved capacity. A hold that is already due becomes `expired` on the same path.

```mermaid
sequenceDiagram
  participant Client
  participant API
  participant DB

  Client->>API: POST cancel
  API->>DB: lock allocation
  alt still held
    DB-->>API: status cancelled, reserved freed
    API-->>Client: 200
  else already due
    DB-->>API: status expired, reserved freed
    API-->>Client: 200
  end
```

The sweep repeats that expiry for due holds without a customer request.

## Release

`POST /v1/allocations/{id}/release` returns `allocated` capacity to the pools. A still-`committed` allocation is refused while provisioning may still succeed. This route does not call an external destroy API and does not refund the wallet charge.

```mermaid
sequenceDiagram
  participant Caller
  participant API
  participant DB

  Caller->>API: POST release
  API->>DB: lock allocation and pools
  alt allocated
    DB-->>API: status released, allocated freed
    API-->>Caller: 200
  else committed
    API-->>Caller: 409 still provisioning
  end
```

`POST /v1/admin/allocations/{id}/release` uses the same body and idempotency key. It may release a `committed` allocation. The reconciliation worker does the same after lookup reports the resource missing, through its own usecase rather than this route.

## Provisioning

The provisioning worker leases `committed` allocations. If the resource already exists, that id is stored. A permanent error stops retries. An ambiguous error keeps the capacity.

```mermaid
sequenceDiagram
  participant Worker
  participant Resource
  participant DB

  Worker->>DB: claim due committed rows
  Worker->>Resource: lookup by allocation
  alt resource exists
    Worker->>DB: status allocated
  else not found
    Worker->>Resource: provision
    Resource-->>Worker: external resource id
    Worker->>DB: status allocated
  end
```

## Reconciliation

The reconciliation worker asks the resource service about `allocated` rows. Only a definitive `not_found` releases capacity. A network failure stays `unknown` and leaves the capacity in place.

```mermaid
sequenceDiagram
  participant Worker
  participant Resource
  participant API

  Worker->>Resource: lookup allocated resource
  alt exists
    Resource-->>Worker: keep capacity
  else not_found
    Worker->>API: release as reconciliation
  else unknown
    Resource-->>Worker: leave capacity
  end
```
