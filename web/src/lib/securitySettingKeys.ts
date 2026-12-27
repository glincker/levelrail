export const LOGIN_LIMIT_KEYS = [
  'auth.engine_rate_limit_per_ip',
  'auth.engine_rate_limit_per_email',
  'auth.mfa_max_failures',
  'auth.mfa_lockout',
] as const

export const LOGIN_LINK_ENABLED_KEY = 'auth.login_link_enabled'

export const LOGIN_LINK_KEYS = [
  LOGIN_LINK_ENABLED_KEY,
  'auth.login_link_ttl_seconds',
] as const

// ref: 3abc48ca9fca
