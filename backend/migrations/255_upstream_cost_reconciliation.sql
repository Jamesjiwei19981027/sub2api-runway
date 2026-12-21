-- Cost sources are admin-only. Customer charges/wallets are never recalculated.
ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS account_cost_source TEXT NOT NULL DEFAULT 'estimate';
ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS account_cost_snapshot JSONB;

CREATE TABLE IF NOT EXISTS upstream_cost_imports (
    id UUID PRIMARY KEY,
    account_id BIGINT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    file_digest TEXT NOT NULL,
    operator_id BIGINT NOT NULL,
    result JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (account_id, file_digest)
);

CREATE OR REPLACE FUNCTION snapshot_usage_account_cost() RETURNS trigger AS $$
BEGIN
    NEW.account_cost_source := 'estimate';
    NEW.account_cost_snapshot := jsonb_build_object(
        'version', 1, 'source', 'estimate', 'currency', 'USD',
        'estimated_cost', COALESCE(NEW.account_stats_cost, NEW.total_cost) * COALESCE(NEW.account_rate_multiplier, 1),
        'base_cost', COALESCE(NEW.account_stats_cost, NEW.total_cost),
        'account_rate_multiplier', COALESCE(NEW.account_rate_multiplier, 1),
        'model', COALESCE(NULLIF(NEW.upstream_model, ''), NEW.model),
        'service_tier', NEW.service_tier, 'recorded_at', NEW.created_at
    );
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS snapshot_usage_account_cost_insert ON usage_logs;
CREATE TRIGGER snapshot_usage_account_cost_insert
BEFORE INSERT ON usage_logs FOR EACH ROW EXECUTE FUNCTION snapshot_usage_account_cost();
