package dbaccess

import (
	"context"
	"fmt"
	"strings"
)

const regrantTag = "$lr_grant$"

// RegrantSQL gives an existing role its preset again after the public schema was replaced. It does nothing for a role
// that is gone, and it opens no transaction, so it can run inside the one that replaced the schema.
func RegrantSQL(role, adminRole string, preset Preset) (string, error) {
	// ref: b9b099fcc3fe
	if err := validateIdent(role); err != nil {
		return "", err
	}
	if err := validateIdent(adminRole); err != nil {
		return "", err
	}
	if !ValidPreset(preset) {
		return "", fmt.Errorf("%w: %q", ErrPreset, preset)
	}
	if strings.Contains(role+adminRole, regrantTag) {
		return "", fmt.Errorf("%w: %q", ErrRoleName, role)
	}
	r := QuoteIdent(role)
	return fmt.Sprintf("DO %[1]s BEGIN\nIF EXISTS (SELECT FROM pg_catalog.pg_roles WHERE rolname = %[2]s) THEN\nGRANT USAGE ON SCHEMA public TO %[3]s;\n%[4]sEND IF;\nEND %[1]s;\n",
		regrantTag, QuoteLiteral(role), r, presetGrants(preset, r, QuoteIdent(adminRole))), nil
}

// ReplacePresetSQL takes away what an existing role may do in the public schema and gives it preset instead.
func ReplacePresetSQL(role, adminRole string, preset Preset) (string, error) {
	grant, err := RegrantSQL(role, adminRole, preset)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`BEGIN;
REVOKE ALL PRIVILEGES ON ALL TABLES IN SCHEMA public FROM %[1]s;
REVOKE ALL PRIVILEGES ON ALL SEQUENCES IN SCHEMA public FROM %[1]s;
REVOKE ALL PRIVILEGES ON ALL FUNCTIONS IN SCHEMA public FROM %[1]s;
REVOKE ALL PRIVILEGES ON SCHEMA public FROM %[1]s;
ALTER DEFAULT PRIVILEGES FOR ROLE %[2]s IN SCHEMA public REVOKE ALL PRIVILEGES ON TABLES FROM %[1]s;
ALTER DEFAULT PRIVILEGES FOR ROLE %[2]s IN SCHEMA public REVOKE ALL PRIVILEGES ON SEQUENCES FROM %[1]s;
ALTER ROLE %[1]s RESET default_transaction_read_only;
%[3]sCOMMIT;
`, QuoteIdent(role), QuoteIdent(adminRole), grant), nil
}

// SetPreset replaces an existing role's rights with preset. Its password and sessions stay.
func (p Postgres) SetPreset(ctx context.Context, role string, preset Preset) error {
	if err := p.mutable(ctx, role); err != nil {
		return err
	}
	script, err := ReplacePresetSQL(role, p.Admin, preset)
	if err != nil {
		return err
	}
	if _, err := p.run(ctx, script); err != nil {
		return fmt.Errorf("set rights of role %q: %w", role, err)
	}
	return nil
}
