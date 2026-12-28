-- Adds storage for per server safety backup before patching.
CREATE TABLE node_patch_safety (
    node_id TEXT PRIMARY KEY
);
