package dbaccess

import (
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
