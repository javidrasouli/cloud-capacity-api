# Service

The Capacity API sells cloud capacity. One request is one customer, one product, and a quantity. The product recipe is frozen onto the allocation, and every pool counter, contract quota, and sales limit moves in the same database transaction.

## Components

```mermaid
flowchart LR
  client[Client]
  api[CapacityAPI]
  pg[(Postgres)]
  wallet[Wallet]
  resource[ResourceService]

  client -->|HTTP| api
  api -->|capacity and notices| pg
  api -->|reserve charge| wallet
  api -->|provision and lookup| resource
  walletWorker[WalletNoticeWorker] -->|outcome| wallet
  api --- walletWorker
  api --- provisionWorker[ProvisionWorker]
  provisionWorker -->|provision and lookup| resource
  api --- reconcileWorker[ReconcileWorker]
  reconcileWorker -->|lookup| resource
  api --- sweepWorker[SweepWorker]
```

All four workers run in the same process. Postgres is where capacity and the wallet outcome stay durable. An empty wallet or resource-service URL selects an in-process stub that approves every check.

## Inside the process

```mermaid
flowchart TB
  http[HTTP handlers]
  usecase[Allocation usecase]
  policy[Capacity policy]
  repo[Postgres repositories]
  workers[Sweep Provision Reconcile WalletNotices]

  http --> usecase
  usecase --> policy
  usecase --> repo
  workers --> repo
  workers --> usecase
```

No outbound call runs inside a database transaction. The wallet reservation happens before the commit transaction. Resource provisioning and wallet-outcome delivery happen after the status is stored.

## Status lifecycle

```mermaid
stateDiagram-v2
  [*] --> held: reserve
  held --> committed: commit
  held --> cancelled: cancel
  held --> expired: sweep or due lifecycle
  committed --> allocated: provision
  committed --> released: admin or reconciliation
  allocated --> released: release
```

| Status | Pool counter |
| --- | --- |
| `held` | `reserved` |
| `committed`, `allocated` | `allocated` |
| `cancelled`, `expired`, `released` | freed |

Moving `committed` to `allocated` does not change pool counters. Release returns internal capacity and does not refund the wallet charge.
