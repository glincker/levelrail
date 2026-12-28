// Wire types for the API token resource, matching internal/api/tokens.go's
// tokenResource / createTokenResponse and internal/api/abilities.go's
// ability strings exactly (see that file's validAbilities). Session-only
// endpoints (POST/GET/DELETE /api/v1/auth/tokens[/{id}]): a bearer token
// can never mint or list or revoke another token, per tokens.go's own doc
// comment on handleCreateToken, so there is no token-authenticated path
// through this file, only the session-authenticated dashboard.

export type Ability =
  'read' | 'read:sensitive' | 'write' | 'write:sensitive' | 'deploy' | 'root'

// Ordered to match abilities.go's validAbilities declaration order, which
// CreateTokenDialog's checkbox list renders in directly.
export const ABILITIES: Ability[] = [
  'read',
  'read:sensitive',
  'write',
  'write:sensitive',
  'deploy',
  'root',
]

// Token-only: lets a token show the owner's sign-in codes and approve new
// browsers. Root does not imply it and no user or role ever holds it.
export const SIGN_IN_APPROVE = 'signin:approve' as const

// Token-only: lets a token reveal secret values with the owner's password.
export const SECRETS_REVEAL = 'secrets:reveal' as const

export type TokenAbility =
  Ability | typeof SIGN_IN_APPROVE | typeof SECRETS_REVEAL

// Keys under tokenExpiry:ability, since ':' in an id is i18next's namespace separator.
export const ABILITY_LABEL_KEY = {
  read: 'read',
  'read:sensitive': 'readSensitive',
  write: 'write',
  'write:sensitive': 'writeSensitive',
  deploy: 'deploy',
  root: 'root',
  [SIGN_IN_APPROVE]: 'signInApprove',
  [SECRETS_REVEAL]: 'secretsReveal',
} as const satisfies Record<TokenAbility, string>

// Shared badge coloring for an ability chip: TokenTable (a token's own
// Abilities) and UserTable (a user's own Abilities) both render the same
// strings, so they share one variant map instead of each picking colors
// independently.
export const ABILITY_BADGE_VARIANT: Record<
  Ability,
  'default' | 'outline' | 'destructive' | 'muted'
> = {
  read: 'outline',
  'read:sensitive': 'outline',
  write: 'default',
  'write:sensitive': 'default',
  deploy: 'default',
  root: 'destructive',
}

export const TOKEN_ABILITY_BADGE_VARIANT: Record<
  TokenAbility,
  'default' | 'outline' | 'destructive' | 'muted'
> = {
  ...ABILITY_BADGE_VARIANT,
  [SIGN_IN_APPROVE]: 'outline',
  [SECRETS_REVEAL]: 'destructive',
}

// Ability picker copy, one line each: a small, legible permission
// surface, not a permission matrix. Shared by
// CreateTokenDialog (an api_tokens row), CreateUserDialog, and
// EditUserAbilitiesDialog (a users row) via components/AbilitiesField.tsx:
// internal/api/abilities.go's validateAbilities is the same function for
// both, so the picker's data lives in one place, not two. Kept in this
// plain data file, not the component file, so AbilitiesField.tsx only
// ever exports a component (react-refresh/only-export-components).
export const ABILITY_OPTIONS: {
  value: Ability
  label: string
  hint: string
}[] = [
  {
    value: 'read',
    label: 'Read',
    hint: 'List and view apps, deploys, domains.',
  },
  {
    value: 'read:sensitive',
    label: 'Read sensitive',
    hint: 'Read env vars and other sensitive fields.',
  },
  {
    value: 'write',
    label: 'Write',
    hint: 'Edit app config, domains, env vars.',
  },
  {
    value: 'write:sensitive',
    label: 'Write sensitive',
    hint: 'Set secret values. Separate from Write: a token scoped to plain Write cannot touch secrets.',
  },
  { value: 'deploy', label: 'Deploy', hint: 'Trigger deploys and rollbacks.' },
  {
    value: 'root',
    label: 'Root',
    hint: 'Everything below. Exclusive of every other ability.',
  },
]

// Mirrors internal/api/abilities.go's own hasAbility: granted includes
// required either directly or via 'root', which implies everything. Used
// client-side to cap what a UI control offers (e.g. InviteMemberDialog's
// role picker) to what the signed-in session actually holds; the
// server-side check (handleCreateInvite's own privilege cap) is the real
// security boundary, this is only a UX nicety on top of it.
export function hasAbility(granted: Ability[], required: Ability): boolean {
  return granted.includes(required) || granted.includes('root')
}

// Mirrors abilities.go's own validateAbilities exclusivity rule:
// selecting root clears every other checkbox;
// selecting any other checkbox clears root if it was set. Root is never
// left combined with anything else, matching what the server would
// reject anyway, rather than letting the UI produce an invalid
// combination for validateAbilities to bounce back as a 400.
export function toggleAbility(current: Ability[], ability: Ability): Ability[] {
  if (ability === 'root') {
    return current.includes('root') ? [] : ['root']
  }
  const withoutRoot = current.filter((a) => a !== 'root')
  return withoutRoot.includes(ability)
    ? withoutRoot.filter((a) => a !== ability)
    : [...withoutRoot, ability]
}

// Matches tokenResource exactly: `token` (the plaintext secret) is
// deliberately absent here, it only ever appears on
// CreateTokenResponse, and only in the one response that mints it.
export interface TokenAgent {
  name: string
  description?: string
}

export interface TokenResource {
  id: string
  name: string
  abilities: TokenAbility[]
  // read_only when nothing the token holds can change anything.
  access?: 'read_only' | 'can_change'
  // Set when the token was issued to an AI agent (internal/api/agent_identity.go).
  agent?: TokenAgent
  created_at: string
  last_used_at?: string
  expires_at?: string
  revoked_at?: string
  // Set while a rotated token still works during its grace period.
  revokes_at?: string
  // Set when the token is limited to one team; team_id "system" marks a platform token.
  scope?: { team_id: string; project_id?: string; team_role?: string }
  // Server the token is bound to and the address it was last seen from.
  instance_id?: string
  last_ip?: string
  // Self-reported by the CLI using the token; shown only.
  client_os?: string
  client_arch?: string
  client_version?: string
  // CIDRs or addresses the token may be used from; absent means any address.
  allowed_networks?: string[]
  confirm_destructive?: boolean
  // Seeded from the dev fixtures file by a dev-mode server; never set in release builds.
  dev_fixture?: boolean
}

export interface CreateTokenRequest {
  name: string
  abilities: TokenAbility[]
  // Omitted applies the server default (90 days); never-expire needs no_expiry.
  expires_in_days?: number
  no_expiry?: boolean
  // Short lifetime such as "15m", refused above the server's tokens.max_ttl.
  ttl?: string
  // Labels the token as issued to an AI agent; audit entries record its name.
  agent?: TokenAgent
  // Limits the token to one project of one team; team_id is required with the others.
  team_id?: string
  project_id?: string
  team_role?: string
  // Limits where the token may be used from; omitted means any address.
  allowed_networks?: string[]
}

// Matches createTokenResponse: tokenResource's fields plus the plaintext
// `token`, present only in this one response shape, never in
// TokenResource / the list endpoint.
export interface CreateTokenResponse extends TokenResource {
  token: string
}

// Matches rotateTokenResponse: the replacement with its one-time secret, the
// id it replaces and when the old one stops working (null when revoked at once).
export interface RotateTokenResponse extends CreateTokenResponse {
  replaces: string
  previous_valid_until?: string | null
}

// Mirrors internal/api's isPlatformToken: system scope and no agent. The
// server also checks the owner, so a 403 stays possible and is shown honestly.
export function isPlatformToken(token: TokenResource): boolean {
  return token.scope?.team_id === 'system' && !token.agent
}
