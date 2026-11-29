-- Elastic build runners: rows owned by the worker, a lease generation for compare-and-swap
-- destroys, and one pending create per architecture even across control plane replicas.
ALTER TABLE node_provisions ADD COLUMN elastic INTEGER NOT NULL DEFAULT 0;
ALTER TABLE node_provisions ADD COLUMN lease_gen INTEGER NOT NULL DEFAULT 0;
ALTER TABLE node_provisions ADD COLUMN arch TEXT NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_node_provisions_elastic_pending
  ON node_provisions (arch)
  WHERE elastic = 1 AND status IN ('creating', 'booting', 'installing', 'enrolling');
