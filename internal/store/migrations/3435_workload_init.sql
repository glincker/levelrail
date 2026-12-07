-- Workload kind, per-node drain behavior and init containers declared in app.yaml.
ALTER TABLE desired_services ADD COLUMN workload TEXT NOT NULL DEFAULT '';
ALTER TABLE desired_services ADD COLUMN per_node_drain TEXT NOT NULL DEFAULT '';
ALTER TABLE desired_services ADD COLUMN init_containers TEXT NOT NULL DEFAULT '';
