-- Rollback limitations:
-- - Rows with status='allocated' cannot be represented by older application
--   revisions that only understand committed/held/released. Before rolling
--   back, migrate allocated rows to committed (keeping external_resource_id
--   out-of-band) or ensure no allocated rows remain.
-- - Dropping columns discards provisioning retry/lease metadata.

DROP INDEX IF EXISTS allocations_allocated_reconcile_idx;
DROP INDEX IF EXISTS allocations_pending_provisioning_idx;

ALTER TABLE allocations
    DROP CONSTRAINT IF EXISTS allocations_lease_pair,
    DROP CONSTRAINT IF EXISTS allocations_provision_attempts_nonnegative;

ALTER TABLE allocations
    DROP COLUMN IF EXISTS provisioned_at,
    DROP COLUMN IF EXISTS lease_token,
    DROP COLUMN IF EXISTS lease_until,
    DROP COLUMN IF EXISTS last_provision_error,
    DROP COLUMN IF EXISTS next_retry_at,
    DROP COLUMN IF EXISTS provision_attempts,
    DROP COLUMN IF EXISTS external_resource_id;
