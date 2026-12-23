// Everyday words mapped to item keys, best destination first. Pure data for paletteRank.ts.
export const PALETTE_INTENTS: readonly {
  terms: readonly string[]
  keys: readonly string[]
}[] = [
  {
    terms: ['domain', 'domains', 'custom domain'],
    keys: ['nav-domains', 'nav-dns', 'settings-certificates'],
  },
  {
    terms: ['url', 'dashboard url', 'public url', 'address', 'hostname'],
    keys: ['settings-platform-dashboard-address', 'nav-domains'],
  },
  {
    terms: ['passkey', 'passkeys', 'webauthn', 'touch id', 'face id'],
    keys: ['field-passkeys'],
  },
  {
    terms: ['password', 'change password', 'reset password'],
    keys: ['field-password', 'field-passkeys', 'settings-security'],
  },
  {
    terms: ['2fa', 'mfa', 'otp', 'totp', 'two factor', 'authenticator'],
    keys: ['field-two-factor', 'field-passkeys'],
  },
  {
    terms: ['tunnel', 'cloudflared', 'cloudflare tunnel'],
    keys: ['settings-cloudflare-tunnel', 'nav-hubs-cloudflare-tunnels'],
  },
  {
    terms: ['tailscale', 'tailnet', 'funnel'],
    keys: ['settings-tailscale'],
  },
  {
    terms: ['https', 'ssl', 'enable https'],
    keys: ['settings-platform-enable-https', 'settings-certificates'],
  },
  {
    terms: ['certificate', 'certificates', 'cert', 'tls'],
    keys: ['settings-certificates', 'settings-platform-enable-https'],
  },
  {
    terms: ['port', 'ports', 'open port'],
    keys: ['nav-firewall', 'settings-firewall'],
  },
  {
    terms: ['folder', 'folders', 'share', 'smb', 'nfs'],
    keys: ['settings-network-shares', 'nav-pages'],
  },
  {
    terms: ['volume', 'volumes', 'disk', 'disk space'],
    keys: ['nav-storage', 'field-volumes'],
  },
  {
    terms: ['invite', 'invite user', 'add user', 'add member'],
    keys: ['field-invite', 'settings-users'],
  },
  {
    terms: ['user', 'users', 'member', 'members'],
    keys: ['settings-users', 'field-invite'],
  },
  {
    terms: ['backup', 'backups', 'restore'],
    keys: ['nav-backups', 'settings-backup-targets'],
  },
  {
    terms: ['update', 'updates', 'upgrade', 'version'],
    keys: ['settings-updates', 'nav-update-center', 'field-auto-updates'],
  },
  {
    terms: ['dark mode', 'light mode', 'theme', 'colors'],
    keys: ['field-theme', 'settings-appearance', 'action-toggle-theme'],
  },
  {
    terms: ['nas', 'synology'],
    keys: ['nav-nas', 'nav-homelab'],
  },
  {
    terms: ['api key', 'api token', 'token', 'tokens'],
    keys: ['settings-tokens', 'settings-cli-access'],
  },
]
