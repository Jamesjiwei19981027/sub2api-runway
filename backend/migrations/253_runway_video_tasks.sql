CREATE TABLE IF NOT EXISTS runway_video_tasks (
    id TEXT PRIMARY KEY,
    user_id BIGINT NOT NULL,
    api_key_id BIGINT NOT NULL,
    group_id BIGINT NOT NULL,
    account_id BIGINT NOT NULL,
    idempotency_hash TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    status TEXT NOT NULL,
    settled BOOLEAN NOT NULL DEFAULT FALSE,
    payload JSONB NOT NULL,
    next_poll_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    lease_id TEXT NOT NULL DEFAULT '',
    lease_until TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, api_key_id, idempotency_hash)
);
CREATE INDEX IF NOT EXISTS idx_runway_video_tasks_due
    ON runway_video_tasks (next_poll_at) WHERE settled = FALSE;
CREATE INDEX IF NOT EXISTS idx_runway_video_tasks_owner
    ON runway_video_tasks (user_id, api_key_id, created_at DESC);
