-- Per environment on/off values and attribute rules for feature flags.
-- Additive: existing rows get empty values and evaluate as before.
ALTER TABLE feature_flags ADD COLUMN environment_values TEXT NOT NULL DEFAULT '{}';
ALTER TABLE feature_flags ADD COLUMN rules TEXT NOT NULL DEFAULT '[]';
