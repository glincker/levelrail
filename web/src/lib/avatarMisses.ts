export const SELF_AVATAR_URL = '/api/v1/account/avatar'

// Ids that answered 404 or failed, so a list re-render never repeats the request.
export const misses = new Set<string>()

export function avatarUrlFor(userId: string): string {
  return `/api/v1/users/${encodeURIComponent(userId)}/avatar`
}

/** With the stored photo's version in it, the server lets the browser keep the answer for good. */
export function photoUrl(
  base: string,
  version: number | string,
  small: boolean,
): string {
  if (base === '') return ''
  const query = new URLSearchParams()
  if (version) query.set('v', String(version))
  if (small) query.set('size', 'small')
  const q = query.toString()
  return q ? `${base}?${q}` : base
}

export function forgetAvatarMiss(url: string): void {
  misses.delete(url)
}
