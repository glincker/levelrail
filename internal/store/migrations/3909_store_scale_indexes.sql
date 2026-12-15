-- Audit filters on method and client kind had no index and scanned the whole log.
CREATE INDEX IF NOT EXISTS idx_audit_log_method_created ON audit_log (method, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_log_client_kind_created ON audit_log (client_kind, created_at DESC);
