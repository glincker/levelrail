package runtimesettings

// Length limits for secret:// references and connection names.
const (
	KeySecretRefMaxRef      = "secrets.ref_max_ref_bytes"  //nolint:gosec // setting key, not a credential
	KeySecretRefMaxConn     = "secrets.ref_max_conn_bytes" //nolint:gosec // setting key, not a credential
	KeySecretRefMaxPath     = "secrets.ref_max_path_bytes" //nolint:gosec // setting key, not a credential
	KeySecretRefMaxSegments = "secrets.ref_max_path_depth" //nolint:gosec // setting key, not a credential
	KeySecretRefMaxKey      = "secrets.ref_max_key_bytes"  //nolint:gosec // setting key, not a credential

	KeySecretsDrillFailedNamesMax = "secrets.drill_failed_names_max" //nolint:gosec // setting key, not a credential

	KeyVaultLegacyAllowedPrefixes = "vault.legacy_allowed_prefixes"
)

func init() {
	Register(Definition{
		Key: KeySecretRefMaxRef, Category: CategorySecurity, Kind: KindInt, Default: "1024",
		Env: "APP_SECRETREF_MAX_REF", Apply: ApplyLive, CheckValue: intRangeCheck(64, 8192),
		Title:       "Secret references: total length",
		Description: "Longest secret:// reference accepted, in bytes, from 64 to 8192. Longer references are rejected when written, not truncated.",
	})
	Register(Definition{
		Key: KeySecretRefMaxConn, Category: CategorySecurity, Kind: KindInt, Default: "63",
		Env: "APP_SECRETREF_MAX_CONN", Apply: ApplyLive, CheckValue: intRangeCheck(8, 128),
		Title:       "Secret references: connection name length",
		Description: "Longest secret connection name accepted, in bytes, from 8 to 128. Existing longer names keep working for reads but cannot be created again.",
	})
	Register(Definition{
		Key: KeySecretRefMaxPath, Category: CategorySecurity, Kind: KindInt, Default: "512",
		Env: "APP_SECRETREF_MAX_PATH", Apply: ApplyLive, CheckValue: intRangeCheck(16, 4096),
		Title:       "Secret references: path length",
		Description: "Longest path inside a secret reference, in bytes, from 16 to 4096.",
	})
	Register(Definition{
		Key: KeySecretRefMaxSegments, Category: CategorySecurity, Kind: KindInt, Default: "16",
		Env: "APP_SECRETREF_MAX_SEGMENTS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 64),
		Title:       "Secret references: path depth",
		Description: "Most slash separated segments a secret reference path may have, from 1 to 64.",
	})
	Register(Definition{
		Key: KeySecretRefMaxKey, Category: CategorySecurity, Kind: KindInt, Default: "128",
		Env: "APP_SECRETREF_MAX_KEY", Apply: ApplyLive, CheckValue: intRangeCheck(8, 512),
		Title:       "Secret references: key length",
		Description: "Longest key name inside a secret reference, in bytes, from 8 to 512.",
	})
	Register(Definition{
		Key: KeySecretsDrillFailedNamesMax, Category: CategorySecurity, Kind: KindInt, Default: "100",
		Env: "APP_SECRETS_DRILL_FAILED_NAMES_MAX", Apply: ApplyLive, CheckValue: intRangeCheck(1, 10000),
		Title:       "Key drill: failed names listed",
		Description: "Most failed secret names a key drill lists, from 1 to 10000. The counts always cover every value; the report says when the list is cut short.",
	})
	Register(Definition{
		Key: KeyVaultLegacyAllowedPrefixes, Category: CategorySecurity, Kind: KindStringList, Default: "",
		Env: "APP_VAULT_LEGACY_ALLOWED_PREFIXES", Apply: ApplyLive, Risk: RiskWeakensSecurity,
		Title:       "Legacy Vault path prefixes",
		Description: "Vault path prefixes an app env var may read with the platform credential through the legacy vault path and key form. Empty means only root may add one; paths an app already stored keep working. A prefix an owner adds lets writers use paths under it.",
	})
}
