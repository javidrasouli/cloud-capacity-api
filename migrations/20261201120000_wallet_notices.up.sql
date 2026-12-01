-- Wallet attempt fences a reservation so a late release cannot free a newer
-- or already settled charge. Notices are delivered by a worker, not by the
-- commit request.

ALTER TABLE allocations
    ADD COLUMN wallet_attempt INTEGER NOT NULL DEFAULT 0;

ALTER TABLE allocations
    ADD CONSTRAINT allocations_wallet_attempt_nonnegative
        CHECK (wallet_attempt >= 0);

CREATE TABLE wallet_notices (
    allocation_id TEXT PRIMARY KEY REFERENCES allocations (id),
    outcome TEXT NOT NULL CHECK (outcome IN ('committed', 'rolled_back')),
    attempt INTEGER NOT NULL CHECK (attempt > 0),
    deliver_at TIMESTAMPTZ NOT NULL,
    delivered_at TIMESTAMPTZ,
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0)
);

CREATE INDEX wallet_notices_due_idx
    ON wallet_notices (deliver_at, allocation_id)
    WHERE delivered_at IS NULL;
