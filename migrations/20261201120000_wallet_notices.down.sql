DROP TABLE IF EXISTS wallet_notices;

ALTER TABLE allocations DROP CONSTRAINT IF EXISTS allocations_wallet_attempt_nonnegative;
ALTER TABLE allocations DROP COLUMN IF EXISTS wallet_attempt;
