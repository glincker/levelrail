-- Rule ids an operator turned off on one domain, as a JSON array of integers.
ALTER TABLE domain_waf ADD COLUMN excluded_rule_ids TEXT NOT NULL DEFAULT '[]';
