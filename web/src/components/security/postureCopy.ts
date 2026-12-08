import type security from '../../locales/en/security.json'

export type PostureItemKey = keyof (typeof security)['items']

const KNOWN = new Set<string>([
  'admin_without_mfa',
  'account_flagged',
  'recovery_codes_missing',
  'no_admin_passkey',
  'token_root',
  'token_no_expiry',
  'token_signin_approve',
  'token_unused',
  'sessions_old',
  'new_device_approval_off',
  'secret_reveal_allow',
  'approval_password_only',
  'approval_without_session_allow',
  'code_login_admins',
  'public_exposure',
  'docker_api_exposed',
  'offbox_backup_off',
  'offsite_backup_unencrypted',
  'unsigned_images_allowed',
  'audit_anchor_off',
  'master_key_rotation',
  'secrets_old',
  'tls_not_public',
  'tls_min_version_low',
  'tls_cipher_compatible',
  'token_max_ttl_high',
  'hsts_off',
  'domains_unshielded',
  'saml_open_domains',
  'microsoft_no_tenant',
  'agents_outdated',
  'login_anomalies',
  'agent_token_unnamed',
  'ai_control_admin',
  'agent_tokens_production',
  'prod_env_unprotected',
  'prod_apps_unguarded',
  'audit_sink_none',
  'host_ssh_password_login',
  'host_ssh_root_login',
  'host_security_updates_off',
  'own_mfa',
  'own_recovery_codes',
  'own_account_flagged',
] satisfies PostureItemKey[])

// A rule id the server adds before this copy exists renders as its raw id.
export function postureItemKey(id: string): PostureItemKey | null {
  return KNOWN.has(id) ? (id as PostureItemKey) : null
}
