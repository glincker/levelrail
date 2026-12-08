import { fetchUsers } from '../queries/users'
import { getStoredUsername } from './authStore'

const CACHE_MS = 60_000

let cached: { user: string; at: number; value: Promise<boolean> } | null = null

async function lookup(user: string): Promise<boolean> {
  try {
    const own = (await fetchUsers()).find((u) => u.email === user)
    return own !== undefined && !own.abilities.includes('root')
  } catch {
    return false
  }
}

/**
 * True only when the signed-in account is known to lack root, so root-only
 * reads are skipped instead of polled into 403s. Unknown means false: the
 * server still enforces every ability.
 */
export function isKnownNonRoot(): Promise<boolean> {
  const user = getStoredUsername()
  if (!user) return Promise.resolve(false)
  const now = Date.now()
  if (!cached || cached.user !== user || now - cached.at > CACHE_MS) {
    cached = { user, at: now, value: lookup(user) }
  }
  return cached.value
}

export function resetRootAccessCache(): void {
  cached = null
}

// ref: db6216043c88
