import type {
  ServerLink,
  ServerLinkGrant,
  ServerLinksList,
} from '../../queries/serverLinks'
import type { StatusState } from '../kit/tone'

export type Blocker = 'locked' | 'off' | 'missing' | 'other'

// The server sends one sentence per cause; anything unrecognised is shown as sent.
export function blockerOf(data: ServerLinksList): Blocker | null {
  if (data.emergency_locked) return 'locked'
  if (data.available) return null
  const reason = data.reason ?? ''
  if (reason === 'linking is turned off') return 'off'
  if (reason.includes('not installed')) return 'missing'
  return 'other'
}

export const STATE_SHAPE: Record<ServerLink['state'], StatusState> = {
  pending: 'pending',
  active: 'healthy',
  suspended: 'degraded',
  revoked: 'stopped',
}

export const readableProjects = (grants: ServerLinkGrant[]) =>
  grants.filter((g) => g.kind === 'status').map((g) => g.target)

// Saving replaces every grant, so kinds this screen does not edit are carried over.
export function withReadableProjects(
  grants: ServerLinkGrant[],
  projects: string[],
): ServerLinkGrant[] {
  return [
    ...grants.filter((g) => g.kind !== 'status'),
    ...projects.map((target) => ({ kind: 'status', target })),
  ]
}

const FALLBACK_PORT = 7443

export function defaultLinkAddress(
  hostname: string,
  env: Record<string, unknown> = import.meta.env,
): string {
  const port = Number(env.VITE_LINK_DEFAULT_PORT) || FALLBACK_PORT
  // An IPv6 hostname needs brackets; browsers usually include them already.
  const bare = hostname.replace(/^\[|\]$/g, '')
  return `${bare.includes(':') ? `[${bare}]` : bare}:${String(port)}`
}

// Newest first, with revoked links last.
export const sortLinks = (links: ServerLink[]) =>
  [...links].sort(
    (a, b) =>
      Number(a.state === 'revoked') - Number(b.state === 'revoked') ||
      b.created_at.localeCompare(a.created_at),
  )

// ref: c8c4c10b42ab
