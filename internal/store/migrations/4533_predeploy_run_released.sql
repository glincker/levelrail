-- The releases stopped for this container, so they can be started again after it is gone.
ALTER TABLE predeploy_container_runs ADD COLUMN released TEXT NOT NULL DEFAULT '';
