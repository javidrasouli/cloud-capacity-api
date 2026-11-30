-- Asynchronous provisioning metadata on allocations.
--
-- Legacy handling: existing status='committed' rows keep next_retry_at NULL so
-- the provisioning worker does not blindly re-provision resources created under
-- the previous synchronous Commit path. Operators recover ambiguous legacy rows
-- via authoritative external lookup using the stable allocation id. Do not
-- fabricate external_resource_id values. Do not auto-release legacy capacity.
--
-- Pool allocated counters already include these legacy committed rows; that
-- accounting is unchanged by this migration.

ALTER TABLE allocations
    ADD COLUMN external_resource_id TEXT,
    ADD COLUMN provision_attempts INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN next_retry_at TIMESTAMPTZ,
    ADD COLUMN last_provision_error TEXT,
    ADD COLUMN lease_until TIMESTAMPTZ,
    ADD COLUMN lease_token TEXT,
    ADD COLUMN provisioned_at TIMESTAMPTZ;

ALTER TABLE allocations
    ADD CONSTRAINT allocations_provision_attempts_nonnegative
        CHECK (provision_attempts >= 0);

ALTER TABLE allocations
    ADD CONSTRAINT allocations_lease_pair
        CHECK (
            (lease_until IS NULL AND (lease_token IS NULL OR lease_token = ''))
            OR (lease_until IS NOT NULL AND lease_token IS NOT NULL AND lease_token <> '')
        );

CREATE INDEX allocations_pending_provisioning_idx
    ON allocations (next_retry_at, id)
    WHERE status = 'committed' AND next_retry_at IS NOT NULL;

CREATE INDEX allocations_allocated_reconcile_idx
    ON allocations (id)
    WHERE status = 'allocated';
