export type OAuthConnectionState = 'connected' | 'disabled' | 'unconfigured'

export interface OAuthStateInput {
  enabled: boolean
  client_id?: string
  has_client_secret: boolean
}

// Credentials saved and sign-in switched on is "connected"; credentials
// saved but switched off is "disabled"; anything else still needs setup.
export function connectionState(s: OAuthStateInput): OAuthConnectionState {
  const hasCredentials = Boolean(s.client_id) && s.has_client_secret
  if (!hasCredentials) return 'unconfigured'
  return s.enabled ? 'connected' : 'disabled'
}

export function callbackUrl(origin: string, provider: string): string {
  const base = origin.replace(/\/+$/, '')
  return `${base}/api/v1/auth/oauth/${encodeURIComponent(provider)}/callback`
}

const BRAND_KEYS: Record<string, string> = {
  google: 'google',
  github: 'github',
  microsoft: 'microsoft',
  oidc: 'openid',
}

export function brandKeyFor(provider: string): string {
  return BRAND_KEYS[provider] ?? provider
}

export const PROVIDER_NAMES: Record<string, string> = {
  google: 'Google',
  github: 'GitHub',
  microsoft: 'Microsoft',
  gitlab: 'GitLab',
  bitbucket: 'Bitbucket',
  discord: 'Discord',
  slack: 'Slack',
  linkedin: 'LinkedIn',
  twitch: 'Twitch',
  facebook: 'Facebook',
  linear: 'Linear',
  vercel: 'Vercel',
  huggingface: 'Hugging Face',
  figma: 'Figma',
  salesforce: 'Salesforce',
  codeberg: 'Codeberg',
  cognito: 'Amazon Cognito',
  dropbox: 'Dropbox',
  kakao: 'Kakao',
  patreon: 'Patreon',
}

// Where each provider lets you register an app. Self-hosted ones have no fixed address.
export const PROVIDER_CONSOLES: Record<string, string> = {
  google: 'https://console.cloud.google.com/auth/clients',
  github: 'https://github.com/settings/developers',
  microsoft: 'https://entra.microsoft.com/',
  gitlab: 'https://gitlab.com/-/user_settings/applications',
  discord: 'https://discord.com/developers/applications',
  slack: 'https://api.slack.com/apps',
  linkedin: 'https://www.linkedin.com/developers/apps',
  twitch: 'https://dev.twitch.tv/console/apps',
  facebook: 'https://developers.facebook.com/apps',
  dropbox: 'https://www.dropbox.com/developers/apps',
  huggingface: 'https://huggingface.co/settings/applications/new',
}
