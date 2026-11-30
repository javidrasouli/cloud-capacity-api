ALTER TABLE idempotency_keys
    ALTER COLUMN created_at SET DEFAULT now();
