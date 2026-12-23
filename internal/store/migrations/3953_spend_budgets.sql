-- A server's price snapshot, who asked for it, when it stopped costing and which plugin build made it, so spend per scope is summed from the row alone.
ALTER TABLE node_provisions ADD COLUMN price_monthly_micros INTEGER NOT NULL DEFAULT 0;
ALTER TABLE node_provisions ADD COLUMN price_currency TEXT NOT NULL DEFAULT '';
ALTER TABLE node_provisions ADD COLUMN actor_type TEXT NOT NULL DEFAULT '';
ALTER TABLE node_provisions ADD COLUMN actor_id TEXT NOT NULL DEFAULT '';
ALTER TABLE node_provisions ADD COLUMN released_at TEXT NOT NULL DEFAULT '';
ALTER TABLE node_provisions ADD COLUMN plugin_version TEXT NOT NULL DEFAULT '';
ALTER TABLE node_provisions ADD COLUMN plugin_digest TEXT NOT NULL DEFAULT '';
UPDATE node_provisions SET released_at = updated_at WHERE status = 'destroyed';
CREATE INDEX idx_node_provisions_team_created ON node_provisions (team_id, created_at);
CREATE INDEX idx_node_provisions_actor_created ON node_provisions (actor_id, created_at);

-- One spend limit per scope and provider. Money is integer millionths of a unit. Empty scope_id is the whole install, empty provider is every provider.
CREATE TABLE spend_budgets (
    id TEXT PRIMARY KEY,
    scope_type TEXT NOT NULL CHECK (scope_type IN ('instance', 'team', 'user', 'project')),
    scope_id TEXT NOT NULL DEFAULT '',
    provider TEXT NOT NULL DEFAULT '',
    period TEXT NOT NULL DEFAULT 'monthly',
    amount_micros INTEGER NOT NULL CHECK (amount_micros >= 0),
    currency TEXT NOT NULL CHECK (length(currency) = 3),
    enforcement TEXT NOT NULL DEFAULT 'lock' CHECK (enforcement IN ('lock', 'warn')),
    warn_threshold_percent INTEGER NOT NULL DEFAULT 0 CHECK (warn_threshold_percent BETWEEN 0 AND 100),
    max_price_per_server_micros INTEGER NOT NULL DEFAULT 0 CHECK (max_price_per_server_micros >= 0),
    note TEXT NOT NULL DEFAULT '',
    version INTEGER NOT NULL DEFAULT 1,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_by TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL,
    CHECK ((scope_type = 'instance') = (scope_id = '')),
    UNIQUE (scope_type, scope_id, provider, period)
);
CREATE INDEX idx_spend_budgets_scope ON spend_budgets (scope_type, scope_id);

-- State changes and refusals of the spend lock, pruned by age.
CREATE TABLE spend_budget_events (
    id TEXT PRIMARY KEY,
    budget_id TEXT NOT NULL DEFAULT '',
    event TEXT NOT NULL CHECK (event IN ('warn', 'locked', 'refused', 'changed')),
    detail TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE INDEX idx_spend_budget_events_budget ON spend_budget_events (budget_id, created_at);
CREATE INDEX idx_spend_budget_events_created ON spend_budget_events (created_at);
