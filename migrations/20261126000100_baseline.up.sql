BEGIN;

CREATE TABLE regions (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL
);

CREATE TABLE resource_pools (
    region_id TEXT NOT NULL REFERENCES regions (id),
    kind TEXT NOT NULL,
    mode TEXT NOT NULL,
    quantum BIGINT NOT NULL CHECK (quantum > 0),
    total BIGINT NOT NULL CHECK (total >= 0),
    reserved BIGINT NOT NULL CHECK (reserved >= 0),
    allocated BIGINT NOT NULL CHECK (allocated >= 0),
    version BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (region_id, kind),
    CHECK (reserved + allocated <= total)
);

CREATE TABLE products (
    id TEXT PRIMARY KEY,
    code TEXT NOT NULL,
    name TEXT NOT NULL,
    region_id TEXT NOT NULL REFERENCES regions (id),
    requirements JSONB NOT NULL,
    sales_limit INT,
    hold_ttl_ns BIGINT NOT NULL,
    active BOOLEAN NOT NULL,
    UNIQUE (region_id, code)
);

CREATE TABLE product_sales (
    product_id TEXT PRIMARY KEY REFERENCES products (id),
    count INT NOT NULL CHECK (count >= 0)
);

CREATE TABLE customers (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL
);

CREATE TABLE resource_quotas (
    customer_id TEXT NOT NULL REFERENCES customers (id),
    region_id TEXT NOT NULL,
    kind TEXT NOT NULL,
    limit_amount BIGINT NOT NULL CHECK (limit_amount >= 0),
    PRIMARY KEY (customer_id, region_id, kind)
);

CREATE TABLE product_quotas (
    customer_id TEXT NOT NULL REFERENCES customers (id),
    product_id TEXT NOT NULL REFERENCES products (id),
    limit_count INT NOT NULL CHECK (limit_count >= 0),
    PRIMARY KEY (customer_id, product_id)
);

CREATE TABLE customer_resource_usage (
    customer_id TEXT NOT NULL REFERENCES customers (id),
    region_id TEXT NOT NULL,
    kind TEXT NOT NULL,
    amount BIGINT NOT NULL CHECK (amount >= 0),
    PRIMARY KEY (customer_id, region_id, kind)
);

CREATE TABLE customer_product_usage (
    customer_id TEXT NOT NULL REFERENCES customers (id),
    product_id TEXT NOT NULL REFERENCES products (id),
    count INT NOT NULL CHECK (count >= 0),
    PRIMARY KEY (customer_id, product_id)
);

CREATE TABLE allocations (
    id TEXT PRIMARY KEY,
    customer_id TEXT NOT NULL REFERENCES customers (id),
    product_id TEXT NOT NULL REFERENCES products (id),
    region_id TEXT NOT NULL,
    quantity INT NOT NULL CHECK (quantity > 0),
    status TEXT NOT NULL,
    client_request_id TEXT,
    resources JSONB NOT NULL,
    metadata JSONB NOT NULL DEFAULT '{}',
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);

CREATE UNIQUE INDEX allocations_client_request
    ON allocations (customer_id, client_request_id)
    WHERE client_request_id IS NOT NULL AND client_request_id <> '';

CREATE INDEX allocations_customer_created
    ON allocations (customer_id, created_at DESC, id DESC);

CREATE INDEX allocations_due
    ON allocations (expires_at)
    WHERE status = 'held';

CREATE TABLE idempotency_keys (
    customer_id TEXT NOT NULL,
    idem_key TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    http_status INT NOT NULL,
    response JSONB NOT NULL,
    allocation_id TEXT,
    complete BOOLEAN NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (customer_id, idem_key)
);

CREATE INDEX idempotency_expiry ON idempotency_keys (expires_at);

CREATE TABLE audit_events (
    id TEXT PRIMARY KEY,
    allocation_id TEXT,
    customer_id TEXT,
    event_type TEXT NOT NULL,
    actor TEXT NOT NULL,
    at TIMESTAMPTZ NOT NULL,
    detail JSONB NOT NULL
);

CREATE INDEX audit_by_allocation ON audit_events (allocation_id, at, id);

COMMIT;
