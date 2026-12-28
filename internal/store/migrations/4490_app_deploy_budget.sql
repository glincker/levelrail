-- Per app deploy time budget; no row means no budget.
CREATE TABLE app_deploy_budgets (
    app_name       TEXT PRIMARY KEY REFERENCES desired_services(name) ON DELETE CASCADE,
    budget_seconds INTEGER NOT NULL,
    updated_at     TEXT NOT NULL DEFAULT ''
);
