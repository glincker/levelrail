-- Lets a deploy context size its deploys: replica count, memory limit and CPU cores.
ALTER TABLE app_context_config ADD COLUMN replicas INTEGER NOT NULL DEFAULT 0;
ALTER TABLE app_context_config ADD COLUMN memory TEXT NOT NULL DEFAULT '';
ALTER TABLE app_context_config ADD COLUMN cpu REAL NOT NULL DEFAULT 0;
