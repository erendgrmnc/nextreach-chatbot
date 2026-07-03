-- +goose Up
-- Idempotency-Key support (plan §3, pulled in from P3+): replaying a stored
-- response makes the fallback-form submit safe to retry on flaky networks.
CREATE TABLE idempotency_keys (
    session_id UUID NOT NULL REFERENCES sessions(id),
    key        TEXT NOT NULL,
    response   JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (session_id, key) -- scoped per session: keys never leak across visitors
);

-- +goose Down
DROP TABLE idempotency_keys;
