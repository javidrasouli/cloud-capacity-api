BEGIN;

DROP INDEX allocations_customer_created;

CREATE INDEX allocations_customer_created
    ON allocations (customer_id, created_at DESC, id DESC);

COMMIT;
